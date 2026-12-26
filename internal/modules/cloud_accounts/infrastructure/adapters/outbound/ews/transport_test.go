package ews

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clientWith(rt http.RoundTripper) *http.Client {
	return &http.Client{Transport: rt, Timeout: 5 * time.Second}
}

func echoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "ok:"+string(body))
	})
}

func post(t *testing.T, client *http.Client, url string, body string) (int, string) {
	t.Helper()
	resp, err := client.Post(url, "text/xml", strings.NewReader(body))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(data)
}

// postExpectingError sends a request the client must refuse and returns its error; a response that arrives anyway is
// closed here.
func postExpectingError(t *testing.T, client *http.Client, url string, body string) error {
	t.Helper()
	resp, err := client.Post(url, "text/xml", strings.NewReader(body))
	if resp != nil {
		_ = resp.Body.Close()
	}
	return err
}

func TestNTLMHandshakeIsDoneOnceOverOneKeptAliveConnection(t *testing.T) {
	t.Parallel()
	ntlm := newNTLMServer(echoHandler())
	srv := httptest.NewTLSServer(ntlm)
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeDomain+`\`+fakeUser, fakePassword))

	for _, payload := range []string{"first", "second body", "third"} {
		status, body := post(t, client, srv.URL, payload)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, "ok:"+payload, body, "the body must be replayed after the challenge")
	}

	handshakes, connections := ntlm.counts()
	assert.Equal(t, 1, handshakes, "NTLM authenticates the connection once; a new handshake means a new connection")
	assert.Equal(t, 1, connections)
}

func TestNTLMWrongPasswordIsRefused(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(newNTLMServer(echoHandler()))
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeDomain+`\`+fakeUser, "wrong password"))

	status, body := post(t, client, srv.URL, "payload")

	assert.Equal(t, http.StatusUnauthorized, status)
	assert.NotContains(t, body, "ok:", "the protected handler must not run")
}

func TestBasicAuthIsUsedWhenTheServerOffersOnlyBasic(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(basicAuth(echoHandler()))
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeUser, fakePassword))

	status, body := post(t, client, srv.URL, "hola")

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "ok:hola", body)
}

func TestPasswordIsNeverSentWithoutAChallenge(t *testing.T) {
	t.Parallel()
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeUser, fakePassword))

	status, _ := post(t, client, srv.URL, "x")

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, []string{""}, seen, "no Authorization header before the server asks for one")
}

func TestPasswordTransportRefusesPlainHTTP(t *testing.T) {
	t.Parallel()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(http.DefaultTransport, fakeUser, fakePassword))

	err := postExpectingError(t, client, srv.URL, "x")

	require.Error(t, err)
	assert.Zero(t, hits, "the request must not leave the process")
	assert.NotContains(t, err.Error(), fakePassword)
}

func TestPasswordTransportRefusesAnotherHostAfterItIsPinned(t *testing.T) {
	t.Parallel()
	first := httptest.NewTLSServer(echoHandler())
	t.Cleanup(first.Close)
	var otherSeen []string
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherSeen = append(otherSeen, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(other.Close)
	client := clientWith(NewPasswordTransport(first.Client().Transport, fakeUser, fakePassword))
	status, _ := post(t, client, first.URL, "one")
	require.Equal(t, http.StatusOK, status)

	err := postExpectingError(t, client, other.URL, "two")

	require.Error(t, err)
	assert.Empty(t, otherSeen, "a second host must receive no request, so no credential")
}

func TestPinHostRefusesSecondHostAndKeepsTheFirst(t *testing.T) {
	t.Parallel()
	rt, ok := NewPasswordTransport(nil, fakeUser, fakePassword).(hostPinner)
	require.True(t, ok, "the password transport must expose host pinning to the adapter")

	require.NoError(t, rt.pinHost("exchange.contoso.com:443"))
	require.NoError(t, rt.pinHost("exchange.contoso.com:443"), "pinning the same host again is harmless")
	assert.Error(t, rt.pinHost("other.contoso.com:443"))
}

func TestBasicHeaderIsOnlyForTheConfiguredUser(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(basicAuth(echoHandler()))
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeUser, "not the password"))

	status, _ := post(t, client, srv.URL, "x")

	assert.Equal(t, http.StatusUnauthorized, status, "a header built from another password must not be accepted")
}

func TestNTLMTransportIsConfiguredForOneKeptAliveConnection(t *testing.T) {
	t.Parallel()
	base := &http.Transport{}
	pt, ok := NewPasswordTransport(base, fakeDomain+`\`+fakeUser, fakePassword).(*passwordTransport)
	require.True(t, ok)
	inner := pt.negotiator.RoundTripper.(drainChallenges).base.(*http.Transport)

	assert.Equal(t, 1, inner.MaxConnsPerHost, "one connection per host: the handshake must stay on it")
	assert.False(t, inner.DisableKeepAlives, "the connection must be kept alive between the handshake steps")
	assert.False(t, inner.ForceAttemptHTTP2, "NTLM does not work over HTTP/2")
	assert.NotNil(t, inner.TLSNextProto)
	assert.Empty(t, inner.TLSNextProto, "HTTP/2 must be disabled on the cloned transport")
	assert.Zero(t, base.MaxConnsPerHost, "the caller's transport must not be modified")
}

func TestConcurrentNTLMRequestsShareOneConnectionWithoutDeadlock(t *testing.T) {
	t.Parallel()
	ntlm := newNTLMServer(echoHandler())
	srv := httptest.NewTLSServer(ntlm)
	t.Cleanup(srv.Close)
	client := clientWith(NewPasswordTransport(srv.Client().Transport, fakeDomain+`\`+fakeUser, fakePassword))

	const workers = 4
	type result struct {
		status int
		body   string
		err    error
	}
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		payload := strings.Repeat("p", i+1)
		go func() {
			resp, err := client.Post(srv.URL, "text/xml", strings.NewReader(payload))
			if err != nil {
				results <- result{err: err}
				return
			}
			data, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			results <- result{status: resp.StatusCode, body: string(data), err: readErr}
		}()
	}
	bodies := map[string]bool{}
	for i := 0; i < workers; i++ {
		r := <-results
		require.NoError(t, r.err)
		require.Equal(t, http.StatusOK, r.status)
		bodies[r.body] = true
	}

	assert.Len(t, bodies, workers, "each request must get its own body back")
	_, connections := ntlm.counts()
	assert.Equal(t, 1, connections)
}
