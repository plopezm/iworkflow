package oauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth"
)

type outcome struct {
	tokens models.TokenSet
	err    error
}

// waitOutcome records the completion of one flow.
func waitOutcome(t *testing.T) (chan outcome, func(models.TokenSet, error)) {
	t.Helper()
	ch := make(chan outcome, 4)
	return ch, func(tokens models.TokenSet, err error) { ch <- outcome{tokens: tokens, err: err} }
}

func expectOutcome(t *testing.T, ch chan outcome) outcome {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("the flow did not complete")
		return outcome{}
	}
}

func googleAccount(t *testing.T) models.Account {
	t.Helper()
	account, err := models.NewAccount("g1", "gmail", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "google-client"})
	require.NoError(t, err)
	return account
}

func adfsAccount(t *testing.T, authority string, port int) models.Account {
	t.Helper()
	account, err := models.NewAccount("e1", "corp", models.KindExchange, models.AuthADFS, models.Settings{
		ClientID: "adfs-client", AuthorityURL: authority, ResourceURI: "https://mail.example.com/", RedirectPort: port,
		EWSURL: authority + "/EWS/Exchange.asmx",
	})
	require.NoError(t, err)
	return account
}

func microsoftAccount(t *testing.T, tenant string) models.Account {
	t.Helper()
	account, err := models.NewAccount("m1", "office", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "ms-client", Tenant: tenant})
	require.NoError(t, err)
	return account
}

// parseAuth returns the authorization URL parsed, and its query.
func parseAuth(t *testing.T, raw string) (*url.URL, url.Values) {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u, u.Query()
}

// callback simulates the browser returning to the loopback listener.
func callback(t *testing.T, redirectURI string, params url.Values) int {
	t.Helper()
	u, err := url.Parse(redirectURI)
	require.NoError(t, err)
	target := "http://127.0.0.1:" + u.Port() + u.Path + "?" + params.Encode()
	resp, err := http.Get(target)
	require.NoError(t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func portOf(t *testing.T, redirectURI string) int {
	t.Helper()
	u, err := url.Parse(redirectURI)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return port
}

func listenerClosed(t *testing.T, port int) bool {
	t.Helper()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		return true
	}
	_ = conn.Close()
	return false
}

func TestGoogleAuthorizationURLCarriesPKCEStateAndTheScopes(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)

	raw, err := client.Authorize(context.Background(), googleAccount(t), "", complete)
	require.NoError(t, err)

	u, q := parseAuth(t, raw)
	assert.Equal(t, "accounts.google.com", u.Host)
	assert.Equal(t, "/o/oauth2/v2/auth", u.Path)
	assert.Equal(t, "google-client", q.Get("client_id"))
	assert.Equal(t, "code", q.Get("response_type"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Equal(t, "offline", q.Get("access_type"))
	assert.Equal(t, "consent", q.Get("prompt"))
	assert.Regexp(t, `^http://127\.0\.0\.1:\d+/callback$`, q.Get("redirect_uri"))
	assert.Len(t, q.Get("state"), 43, "state is 256 random bits")
	assert.Regexp(t, `^[A-Za-z0-9_-]{43}$`, q.Get("code_challenge"))
	scopes := strings.Fields(q.Get("scope"))
	assert.ElementsMatch(t, []string{
		"https://www.googleapis.com/auth/gmail.readonly", "https://www.googleapis.com/auth/gmail.compose",
		"https://www.googleapis.com/auth/drive.readonly", "https://www.googleapis.com/auth/drive.file",
	}, scopes)
}

func TestMicrosoftAuthorizationURLUsesTheTenantAndLocalhost(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)

	raw, err := client.Authorize(context.Background(), microsoftAccount(t, "contoso.onmicrosoft.com"), "", complete)
	require.NoError(t, err)

	u, q := parseAuth(t, raw)
	assert.Equal(t, "login.microsoftonline.com", u.Host)
	assert.Equal(t, "/contoso.onmicrosoft.com/oauth2/v2.0/authorize", u.Path)
	assert.Regexp(t, `^http://localhost:\d+/callback$`, q.Get("redirect_uri"))
	assert.ElementsMatch(t, []string{"offline_access", "User.Read", "Mail.ReadWrite", "Mail.Send", "Files.ReadWrite"}, strings.Fields(q.Get("scope")))
	assert.Empty(t, q.Get("access_type"), "access_type is a Google parameter")
}

func TestMicrosoftDefaultTenantIsCommon(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)

	raw, err := client.Authorize(context.Background(), microsoftAccount(t, ""), "", complete)
	require.NoError(t, err)

	u, _ := parseAuth(t, raw)
	assert.Equal(t, "/common/oauth2/v2.0/authorize", u.Path)
}

func TestADFSAuthorizationUsesTheConfiguredPortResourceAndScopes(t *testing.T) {
	port := freePort(t)
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)

	raw, err := client.Authorize(context.Background(), adfsAccount(t, "https://adfs.example.com/adfs", port), "", complete)
	require.NoError(t, err)

	u, q := parseAuth(t, raw)
	assert.Equal(t, "adfs.example.com", u.Host)
	assert.Equal(t, "/adfs/oauth2/authorize", u.Path)
	assert.Equal(t, fmt.Sprintf("http://localhost:%d/callback", port), q.Get("redirect_uri"))
	assert.Equal(t, "https://mail.example.com/", q.Get("resource"))
	assert.Equal(t, "openid offline_access EWS.AccessAsUser.All", q.Get("scope"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
}

func TestADFSListenerFailsWhenTheConfiguredPortIsBusy(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = busy.Close() }()
	port := busy.Addr().(*net.TCPAddr).Port
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)

	_, err = client.Authorize(context.Background(), adfsAccount(t, "https://adfs.example.com/adfs", port), "", complete)

	assert.ErrorIs(t, err, cerrors.ErrOAuthRejected)
}

func TestSuccessfulSignInExchangesTheCodeWithPKCEAndReportsTheTokens(t *testing.T) {
	var verifierOK, bodyOK atomic.Bool
	var authorizationCode atomic.Value
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/oauth2/token" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		challenge, _ := authorizationCode.Load().(string)
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		verifierOK.Store(challenge != "" && base64.RawURLEncoding.EncodeToString(sum[:]) == challenge)
		bodyOK.Store(r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("client_id") == "adfs-client" &&
			r.Form.Get("code") == "auth-code-1" && r.Form.Get("resource") == "https://mail.example.com/")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"access-1","refresh_token":"refresh-1","expires_in":3600,"token_type":"Bearer"}`)
	}))
	defer tokenServer.Close()
	port := freePort(t)
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)
	account := adfsAccount(t, tokenServer.URL, port)

	raw, err := client.Authorize(context.Background(), account, "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)
	authorizationCode.Store(q.Get("code_challenge"))
	redirect := q.Get("redirect_uri")
	status := callback(t, redirect, url.Values{"code": {"auth-code-1"}, "state": {q.Get("state")}})

	assert.Equal(t, http.StatusOK, status)
	got := expectOutcome(t, ch)
	require.NoError(t, got.err)
	assert.Equal(t, "access-1", got.tokens.AccessToken)
	assert.Equal(t, "refresh-1", got.tokens.RefreshToken)
	assert.WithinDuration(t, time.Now().Add(time.Hour), got.tokens.ExpiresAt, time.Minute)
	assert.True(t, verifierOK.Load(), "the verifier hashes to the challenge sent in the authorization URL")
	assert.True(t, bodyOK.Load())
	assert.True(t, listenerClosed(t, port), "the listener is gone once the flow ends")
}

func TestCallbackWithAWrongStateIsRejectedAndTheFlowKeepsWaiting(t *testing.T) {
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"a","refresh_token":"r","expires_in":60}`)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)

	raw, err := client.Authorize(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)

	badStatus := callback(t, q.Get("redirect_uri"), url.Values{"code": {"forged"}, "state": {"not-the-state"}})
	assert.Equal(t, http.StatusBadRequest, badStatus)
	select {
	case <-ch:
		t.Fatal("a callback with the wrong state must not complete the flow")
	case <-time.After(100 * time.Millisecond):
	}

	goodStatus := callback(t, q.Get("redirect_uri"), url.Values{"code": {"real"}, "state": {q.Get("state")}})
	assert.Equal(t, http.StatusOK, goodStatus)
	require.NoError(t, expectOutcome(t, ch).err)
}

func TestProviderDenialCompletesWithARejectedSignIn(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), googleAccount(t), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)

	callback(t, q.Get("redirect_uri"), url.Values{"error": {"access_denied"}, "state": {q.Get("state")}})

	got := expectOutcome(t, ch)
	assert.ErrorIs(t, got.err, cerrors.ErrOAuthRejected)
}

func TestOnlyTheCallbackPathIsServed(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	_, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), googleAccount(t), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)
	port := portOf(t, q.Get("redirect_uri"))

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/other", port))
	require.NoError(t, err)
	_ = resp.Body.Close()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestTheFlowTimesOutAndClosesItsListener(t *testing.T) {
	client := oauth.NewClient(oauth.Options{FlowTimeout: 100 * time.Millisecond})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), googleAccount(t), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)
	port := portOf(t, q.Get("redirect_uri"))

	got := expectOutcome(t, ch)

	assert.ErrorIs(t, got.err, cerrors.ErrOAuthTimeout)
	assert.True(t, listenerClosed(t, port))
}

func TestANewFlowForTheSameAccountCancelsTheOldOneSilently(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	oldCh, oldComplete := waitOutcome(t)
	newCh, newComplete := waitOutcome(t)
	account := googleAccount(t)

	oldRaw, err := client.Authorize(context.Background(), account, "", oldComplete)
	require.NoError(t, err)
	_, oldQ := parseAuth(t, oldRaw)
	oldPort := portOf(t, oldQ.Get("redirect_uri"))

	newRaw, err := client.Authorize(context.Background(), account, "", newComplete)
	require.NoError(t, err)
	_, newQ := parseAuth(t, newRaw)

	assert.True(t, listenerClosed(t, oldPort), "the old listener is closed")
	callback(t, newQ.Get("redirect_uri"), url.Values{"error": {"access_denied"}, "state": {newQ.Get("state")}})
	assert.ErrorIs(t, expectOutcome(t, newCh).err, cerrors.ErrOAuthRejected)
	select {
	case <-oldCh:
		t.Fatal("a cancelled flow must not report a result")
	default:
	}
}

func TestCloseCancelsEveryFlowAndWaitsForThem(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	ch, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), googleAccount(t), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)
	port := portOf(t, q.Get("redirect_uri"))

	require.NoError(t, client.Close())

	assert.True(t, listenerClosed(t, port))
	select {
	case <-ch:
		t.Fatal("a closed client must not report a result")
	default:
	}
	_, err = client.Authorize(context.Background(), googleAccount(t), "", complete)
	assert.Error(t, err, "a closed client starts no flow")
}

func TestATokenEndpointErrorNeverLeaksItsBody(t *testing.T) {
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"code leaked-code-999 secret=top-secret"}`)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "app-secret", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)

	callback(t, q.Get("redirect_uri"), url.Values{"code": {"c"}, "state": {q.Get("state")}})

	got := expectOutcome(t, ch)
	require.Error(t, got.err)
	assert.ErrorIs(t, got.err, cerrors.ErrOAuthRejected)
	assert.NotContains(t, got.err.Error(), "leaked-code-999")
	assert.NotContains(t, got.err.Error(), "top-secret")
	assert.NotContains(t, got.err.Error(), "invalid_grant")
}

func TestTokenExchangeDoesNotFollowRedirects(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/collect", http.StatusTemporaryRedirect)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()
	ch, complete := waitOutcome(t)
	raw, err := client.Authorize(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "", complete)
	require.NoError(t, err)
	_, q := parseAuth(t, raw)

	callback(t, q.Get("redirect_uri"), url.Values{"code": {"c"}, "state": {q.Get("state")}})

	require.Error(t, expectOutcome(t, ch).err)
	assert.Equal(t, int32(0), elsewhere.Load(), "the code and verifier never reach another host")
}

func TestRefreshReturnsTheNewAccessTokenAndAKeptRefreshToken(t *testing.T) {
	var seen url.Values
	var mu sync.Mutex
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		seen = r.Form
		mu.Unlock()
		_, _ = io.WriteString(w, `{"access_token":"fresh","expires_in":900}`)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()

	tokens, err := client.Refresh(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "", "old-refresh")

	require.NoError(t, err)
	assert.Equal(t, "fresh", tokens.AccessToken)
	assert.Empty(t, tokens.RefreshToken, "the caller keeps the previous refresh token")
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "refresh_token", seen.Get("grant_type"))
	assert.Equal(t, "old-refresh", seen.Get("refresh_token"))
	assert.Equal(t, "https://mail.example.com/", seen.Get("resource"))
}

func TestRefusedRefreshIsUnauthorized(t *testing.T) {
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"refresh-token-value expired"}`)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()

	_, err := client.Refresh(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "", "refresh-token-value")

	assert.ErrorIs(t, err, cerrors.ErrUnauthorized)
	assert.NotContains(t, err.Error(), "refresh-token-value")
}

func TestAnUnavailableTokenEndpointIsNotAnAuthorizationRefusal(t *testing.T) {
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer tokenServer.Close()
	client := oauth.NewClient(oauth.Options{HTTPClient: tokenServer.Client()})
	defer func() { _ = client.Close() }()

	_, err := client.Refresh(context.Background(), adfsAccount(t, tokenServer.URL, freePort(t)), "", "r")

	assert.Error(t, err)
	assert.False(t, errors.Is(err, cerrors.ErrUnauthorized))
}

func TestRefreshRefusesPasswordAccounts(t *testing.T) {
	client := oauth.NewClient(oauth.Options{})
	defer func() { _ = client.Close() }()
	password, err := models.NewAccount("p", "pw", models.KindExchange, models.AuthPassword, models.Settings{
		EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "bot",
	})
	require.NoError(t, err)

	_, err = client.Refresh(context.Background(), password, "", "r")

	assert.ErrorIs(t, err, cerrors.ErrWrongAuth)
}

// freePort returns a loopback port that is free at the time of the call.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())
	return port
}
