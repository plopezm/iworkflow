// Package oauth implements the OAuth client port for Google, Microsoft and AD FS. It is stdlib only.
//
// A sign-in is the authorization code flow with PKCE (S256) and a random state. The redirect goes to a loopback
// listener on 127.0.0.1 that lives only while its flow does: one flow per account, one accepted callback per flow, a
// five minute timeout, and no listener once the flow ends. Token requests have explicit timeouts, never follow a
// redirect, and their errors carry no code, token, secret or response body.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	defaultGoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultGoogleTokenURL    = "https://oauth2.googleapis.com/token"
	defaultMicrosoftLoginURL = "https://login.microsoftonline.com"
	defaultFlowTimeout       = 5 * time.Minute
	// tokenTimeout bounds one token request (exchange or refresh) end to end.
	tokenTimeout = 30 * time.Second
	// shutdownTimeout bounds the wait for the callback page to finish when a flow ends.
	shutdownTimeout = 2 * time.Second
	// maxTokenResponse caps what a token response may weigh.
	maxTokenResponse int64 = 64 << 10
	callbackPath           = "/callback"
	// defaultExpiresIn is used when a provider omits expires_in.
	defaultExpiresIn int64 = 3600

	googleScopes    = "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/gmail.compose https://www.googleapis.com/auth/drive.readonly https://www.googleapis.com/auth/drive.file"
	microsoftScopes = "offline_access User.Read Mail.ReadWrite Mail.Send Files.ReadWrite"
	adfsScopes      = "openid offline_access EWS.AccessAsUser.All"
)

// Options overrides the defaults. The zero value uses the real providers.
type Options struct {
	// HTTPClient performs the token requests. Its redirect policy is replaced: redirects are never followed.
	HTTPClient *http.Client
	// FlowTimeout bounds one browser sign-in. Zero means five minutes.
	FlowTimeout time.Duration
	// GoogleAuthURL, GoogleTokenURL and MicrosoftLoginURL replace the provider base URLs (tests only).
	GoogleAuthURL     string
	GoogleTokenURL    string
	MicrosoftLoginURL string
}

// Client runs the sign-ins and the refreshes. Close it when the application stops.
type Client struct {
	http           *http.Client
	googleAuth     string
	googleToken    string
	microsoftLogin string
	flowTimeout    time.Duration
	authorizeMu    sync.Mutex
	mu             sync.Mutex
	flows          map[string]*flow
	closed         bool
	wg             sync.WaitGroup
}

var _ outbound.OAuthClient = (*Client)(nil)

// NewClient builds the client.
func NewClient(opts Options) *Client {
	hc := &http.Client{Timeout: tokenTimeout}
	if opts.HTTPClient != nil {
		copied := *opts.HTTPClient
		hc = &copied
	}
	if hc.Timeout <= 0 {
		hc.Timeout = tokenTimeout
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return cerrors.ErrRedirectRefused }
	c := &Client{
		http: hc, googleAuth: defaultGoogleAuthURL, googleToken: defaultGoogleTokenURL,
		microsoftLogin: defaultMicrosoftLoginURL, flowTimeout: defaultFlowTimeout, flows: map[string]*flow{},
	}
	if opts.GoogleAuthURL != "" {
		c.googleAuth = opts.GoogleAuthURL
	}
	if opts.GoogleTokenURL != "" {
		c.googleToken = opts.GoogleTokenURL
	}
	if opts.MicrosoftLoginURL != "" {
		c.microsoftLogin = opts.MicrosoftLoginURL
	}
	if opts.FlowTimeout > 0 {
		c.flowTimeout = opts.FlowTimeout
	}
	return c
}

// Authorize opens a loopback listener, builds the authorization URL and starts the flow in the background. The ctx
// only bounds the listen step: the flow outlives the request that started it. complete receives the outcome exactly
// once, unless the flow is cancelled.
func (c *Client) Authorize(ctx context.Context, account models.Account, clientSecret string, complete outbound.CompleteFunc) (string, error) {
	c.authorizeMu.Lock()
	defer c.authorizeMu.Unlock()

	spec, err := c.specFor(account)
	if err != nil {
		return "", err
	}
	// The previous flow of the account releases its port before the new listener is opened.
	c.mu.Lock()
	closed := c.closed
	previous := c.flows[account.ID()]
	c.mu.Unlock()
	if closed {
		return "", fmt.Errorf("%w: the sign-in service is stopped", cerrors.ErrOAuthRejected)
	}
	if previous != nil {
		previous.stop()
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", spec.listenAddr)
	if err != nil {
		return "", fmt.Errorf("%w: cannot listen on the loopback port: %w", cerrors.ErrOAuthRejected, err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://%s:%d%s", spec.redirectHost, port, callbackPath)

	verifier, err := randomToken()
	if err != nil {
		_ = listener.Close()
		return "", err
	}
	state, err := randomToken()
	if err != nil {
		_ = listener.Close()
		return "", err
	}
	authURL, err := buildAuthorizationURL(spec, redirectURI, state, challengeOf(verifier))
	if err != nil {
		_ = listener.Close()
		return "", err
	}

	// The flow outlives the request: it inherits the request's values, never its cancellation.
	flowCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.flowTimeout)
	f := &flow{
		accountID: account.ID(), spec: spec, redirectURI: redirectURI, verifier: verifier, state: state,
		clientSecret: clientSecret, listener: listener, ctx: flowCtx, cancel: cancel,
		codes: make(chan callbackResult, 1), done: make(chan struct{}), complete: complete,
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		_ = listener.Close()
		return "", fmt.Errorf("%w: the sign-in service is stopped", cerrors.ErrOAuthRejected)
	}
	c.flows[account.ID()] = f
	c.wg.Add(1)
	c.mu.Unlock()

	go c.run(flowCtx, f)
	return authURL, nil
}

// Close cancels every flow, closes their listeners and waits for them. A closed client starts no flow.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	active := make([]*flow, 0, len(c.flows))
	for _, f := range c.flows {
		active = append(active, f)
	}
	c.mu.Unlock()
	for _, f := range active {
		f.stop()
	}
	c.wg.Wait()
	return nil
}

// Refresh exchanges a refresh token for a new access token. A refused refresh token is ErrUnauthorized.
func (c *Client) Refresh(ctx context.Context, account models.Account, clientSecret string, refreshToken string) (models.TokenSet, error) {
	spec, err := c.specFor(account)
	if err != nil {
		return models.TokenSet{}, err
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {spec.clientID},
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	if spec.refreshScopes != "" {
		form.Set("scope", spec.refreshScopes)
	}
	for key, values := range spec.tokenExtra {
		form[key] = values
	}
	tokens, err := c.postToken(ctx, spec.tokenURL, form)
	var failure tokenFailure
	if errors.As(err, &failure) && (failure.status == http.StatusBadRequest || failure.status == http.StatusUnauthorized) {
		return models.TokenSet{}, fmt.Errorf("%w: %w", cerrors.ErrUnauthorized, failure)
	}
	return tokens, err
}

// run owns one flow. It waits for the callback, the timeout or a cancellation, always closes the listener before it
// reports, and reports at most once.
func (c *Client) run(flowCtx context.Context, f *flow) {
	defer c.wg.Done()
	defer close(f.done)
	defer c.forget(f)
	defer f.cancel()

	serverDone := make(chan struct{})
	server := &http.Server{Handler: f.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		defer close(serverDone)
		_ = server.Serve(f.listener)
	}()
	code, awaitErr := f.await()
	shutdown(flowCtx, server, serverDone)
	if awaitErr != nil {
		if !errors.Is(awaitErr, errCancelled) {
			f.complete(models.TokenSet{}, awaitErr)
		}
		return
	}

	// The exchange is bounded by tokenTimeout and stops as soon as the flow is cancelled or times out.
	exchangeCtx, cancelExchange := context.WithTimeout(context.WithoutCancel(flowCtx), tokenTimeout)
	defer cancelExchange()
	stopWatch := context.AfterFunc(flowCtx, cancelExchange)
	defer stopWatch()
	tokens, err := c.exchange(exchangeCtx, f, code)
	if err != nil && errors.Is(f.ctx.Err(), context.Canceled) {
		return
	}
	if err != nil && errors.Is(f.ctx.Err(), context.DeadlineExceeded) {
		err = cerrors.ErrOAuthTimeout
	}
	f.complete(tokens, err)
}

func (c *Client) forget(f *flow) {
	c.mu.Lock()
	if c.flows[f.accountID] == f {
		delete(c.flows, f.accountID)
	}
	c.mu.Unlock()
}

func (c *Client) exchange(ctx context.Context, f *flow, code string) (models.TokenSet, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {f.redirectURI},
		"client_id":     {f.spec.clientID},
		"code_verifier": {f.verifier},
	}
	if f.clientSecret != "" {
		form.Set("client_secret", f.clientSecret)
	}
	for key, values := range f.spec.tokenExtra {
		form[key] = values
	}
	tokens, err := c.postToken(ctx, f.spec.tokenURL, form)
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("%w: %w", cerrors.ErrOAuthRejected, err)
	}
	if tokens.RefreshToken == "" {
		return models.TokenSet{}, fmt.Errorf("%w: the provider issued no refresh token", cerrors.ErrOAuthRejected)
	}
	return tokens, nil
}

// postToken sends a token request and parses the answer. Its errors name the status only.
func (c *Client) postToken(ctx context.Context, endpoint string, form url.Values) (models.TokenSet, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("build the token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("the token endpoint could not be reached: %w", redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxTokenResponse))
		return models.TokenSet{}, tokenFailure{status: resp.StatusCode}
	}
	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxTokenResponse)).Decode(&parsed); err != nil {
		return models.TokenSet{}, errors.New("the token response is not valid JSON")
	}
	if parsed.AccessToken == "" {
		return models.TokenSet{}, errors.New("the token response has no access token")
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = defaultExpiresIn
	}
	return models.TokenSet{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(expiresIn) * time.Second),
	}, nil
}

// tokenFailure is a token endpoint answer that is not a success. It carries the status only.
type tokenFailure struct{ status int }

func (e tokenFailure) Error() string {
	return "the token endpoint answered " + strconv.Itoa(e.status)
}

// redactURL drops the request details of a transport error: only the cause text remains.
func redactURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// endpointSpec is everything one provider needs for a sign-in or a refresh.
type endpointSpec struct {
	clientID      string
	authURL       string
	tokenURL      string
	scopes        string
	refreshScopes string
	listenAddr    string
	redirectHost  string
	authExtra     url.Values
	tokenExtra    url.Values
}

func (c *Client) specFor(account models.Account) (endpointSpec, error) {
	settings := account.Settings()
	switch {
	case account.Kind() == models.KindGoogle && account.Auth() == models.AuthOAuth:
		return endpointSpec{
			clientID: settings.ClientID, authURL: c.googleAuth, tokenURL: c.googleToken, scopes: googleScopes,
			listenAddr: "127.0.0.1:0", redirectHost: "127.0.0.1",
			authExtra: url.Values{"access_type": {"offline"}, "prompt": {"consent"}},
		}, nil
	case account.Kind() == models.KindMicrosoft && account.Auth() == models.AuthOAuth:
		tenant := settings.Tenant
		if tenant == "" {
			tenant = models.DefaultTenant
		}
		base := c.microsoftLogin + "/" + tenant + "/oauth2/v2.0"
		return endpointSpec{
			clientID: settings.ClientID, authURL: base + "/authorize", tokenURL: base + "/token",
			scopes: microsoftScopes, refreshScopes: microsoftScopes,
			listenAddr: "127.0.0.1:0", redirectHost: "localhost",
		}, nil
	case account.Kind() == models.KindExchange && account.Auth() == models.AuthADFS:
		resource := url.Values{"resource": {settings.ResourceURI}}
		return endpointSpec{
			clientID: settings.ClientID, authURL: settings.AuthorityURL + "/oauth2/authorize",
			tokenURL: settings.AuthorityURL + "/oauth2/token", scopes: adfsScopes, refreshScopes: adfsScopes,
			listenAddr: "127.0.0.1:" + strconv.Itoa(settings.RedirectPort), redirectHost: "localhost",
			authExtra: resource, tokenExtra: resource,
		}, nil
	default:
		return endpointSpec{}, cerrors.ErrWrongAuth
	}
}

func buildAuthorizationURL(spec endpointSpec, redirectURI string, state string, challenge string) (string, error) {
	u, err := url.Parse(spec.authURL)
	if err != nil {
		return "", fmt.Errorf("%w: the authorization endpoint is invalid", cerrors.ErrOAuthRejected)
	}
	query := u.Query()
	query.Set("client_id", spec.clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", spec.scopes)
	query.Set("state", state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	for key, values := range spec.authExtra {
		query[key] = values
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

// flow is one browser sign-in of one account.
type flow struct {
	accountID    string
	spec         endpointSpec
	redirectURI  string
	verifier     string
	state        string
	clientSecret string
	listener     net.Listener
	ctx          context.Context
	cancel       context.CancelFunc
	codes        chan callbackResult
	done         chan struct{}
	complete     outbound.CompleteFunc
}

type callbackResult struct {
	code   string
	denied bool
}

// errCancelled is internal: a cancelled flow reports nothing.
var errCancelled = errors.New("the flow was cancelled")

// stop cancels the flow and waits until its goroutine has released the listener.
func (f *flow) stop() {
	f.cancel()
	<-f.done
}

// await returns the authorization code, or why the flow ended without one.
func (f *flow) await() (string, error) {
	select {
	case result := <-f.codes:
		if result.denied {
			return "", cerrors.ErrOAuthRejected
		}
		return result.code, nil
	case <-f.ctx.Done():
		if errors.Is(f.ctx.Err(), context.DeadlineExceeded) {
			return "", cerrors.ErrOAuthTimeout
		}
		return "", errCancelled
	}
}

// handler serves only the callback. The state must match before anything else is read; a wrong state is refused and
// the flow keeps waiting for the right one.
func (f *flow) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		query := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(f.state)) != 1 {
			http.Error(w, "the sign-in is not valid, start it again", http.StatusBadRequest)
			return
		}
		if query.Get("error") != "" {
			f.offer(callbackResult{denied: true})
			writeDonePage(w, "The sign-in was not completed. You can close this window.")
			return
		}
		code := query.Get("code")
		if code == "" {
			http.Error(w, "the sign-in is not valid, start it again", http.StatusBadRequest)
			return
		}
		f.offer(callbackResult{code: code})
		writeDonePage(w, "Sign-in complete. You can close this window.")
	})
	return mux
}

// offer hands one result to the flow. Only the first one counts.
func (f *flow) offer(result callbackResult) {
	select {
	case f.codes <- result:
	default:
	}
}

func writeDonePage(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, message)
}

// shutdown closes the server and waits for its serving goroutine. The flow context is already cancelled when a flow
// ends, so only its values are kept: the shutdown bound comes from shutdownTimeout alone.
func shutdown(parent context.Context, server *http.Server, serverDone <-chan struct{}) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), shutdownTimeout)
	defer cancel()
	_ = server.Shutdown(ctx)
	_ = server.Close()
	<-serverDone
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate a random value: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// challengeOf is the PKCE S256 challenge of a verifier.
func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
