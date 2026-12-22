package bots_test

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// httpBotID is the bot the http_request fixtures run as.
const httpBotID string = "httpbot"

// httpFixture is a bot with the http toolset and the tool that serves it, with the given exceptions and network options.
type httpFixture struct {
	t    *testing.T
	tool outbound.Tool
}

// newHTTPFixture builds the http_request tool for a bot with the given exceptions.
func newHTTPFixture(t *testing.T, exceptions []outbound.FetchException, opts ...netguard.Option) httpFixture {
	t.Helper()
	bot, err := models.NewBot(httpBotID, models.BotSpec{
		Name: "http", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: t.TempDir(),
		Toolsets: []models.Toolset{models.ToolHTTP},
	})
	require.NoError(t, err)
	cfg := tools.HTTPConfig{Exceptions: fakeFetchExceptions{allowed: exceptions}}
	registry := application.NewToolRegistry(tools.NewHTTPTools(cfg, append(lanNetwork(), opts...)...))
	offered := registry.For(context.Background(), bot)
	require.Len(t, offered, 1)
	require.Equal(t, "http_request", offered[0].Name())
	return httpFixture{t: t, tool: offered[0]}
}

// call runs http_request with the arguments.
func (f httpFixture) call(args map[string]any) (string, error) {
	f.t.Helper()
	return callTool(f.t, f.tool, args)
}

// recorded is what a test server saw of one request.
type recorded struct {
	method string
	header http.Header
	body   string
}

// recordingServer answers every request with status and body, and records what it received.
type recordingServer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []recorded
	hits atomic.Int64
}

// newRecordingServer starts a server on 127.0.0.1 that answers with the handler and records each request.
func newRecordingServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *recordingServer {
	t.Helper()
	rs := &recordingServer{}
	rs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rs.mu.Lock()
		rs.seen = append(rs.seen, recorded{method: r.Method, header: r.Header.Clone(), body: string(body)})
		rs.mu.Unlock()
		rs.hits.Add(1)
		handler(w, r)
	}))
	t.Cleanup(rs.srv.Close)
	return rs
}

// requests returns what the server received.
func (rs *recordingServer) requests() []recorded {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return append([]recorded(nil), rs.seen...)
}

// exceptionFor returns the exception of the server's host and port.
func (rs *recordingServer) exceptionFor(t *testing.T) outbound.FetchException {
	t.Helper()
	return webHostPort(t, rs.srv.URL)
}

func TestHTTPRequestBlocksLocalAndPrivateDestinationsByDefault(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) })
	f := newHTTPFixture(t, nil)

	out, err := f.call(map[string]any{"method": "POST", "url": lanURL(srv.srv.URL) + "/hook", "body": "{}"})
	require.Error(t, err)
	assert.Empty(t, out)
	assert.Contains(t, err.Error(), "blocked")
	assert.NotContains(t, err.Error(), "127.0.0.1", "the model must not learn the address")
	assert.Zero(t, srv.hits.Load(), "a blocked destination is never contacted")
}

func TestHTTPRequestReachesOnlyTheExactHostAndPortOfAnException(t *testing.T) {
	allowed := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello from the allowed host")) })
	other := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello from another port")) })
	f := newHTTPFixture(t, []outbound.FetchException{allowed.exceptionFor(t)})

	out, err := f.call(map[string]any{"url": lanURL(allowed.srv.URL) + "/status"})
	require.NoError(t, err)
	assert.Contains(t, out, "hello from the allowed host")

	_, err = f.call(map[string]any{"url": lanURL(other.srv.URL) + "/status"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Zero(t, other.hits.Load())
}

func TestHTTPRequestSendsOnlyTheAllowedHeadersAndTheBody(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	f := newHTTPFixture(t, []outbound.FetchException{srv.exceptionFor(t)})

	out, err := f.call(map[string]any{
		"method": "POST", "url": lanURL(srv.srv.URL) + "/items", "body": `{"name":"x"}`,
		"headers": map[string]string{"Content-Type": "application/json", "Accept": "application/json"},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "201")
	require.Len(t, srv.requests(), 1)
	got := srv.requests()[0]
	assert.Equal(t, http.MethodPost, got.method)
	assert.Equal(t, `{"name":"x"}`, got.body)
	assert.Equal(t, "application/json", got.header.Get("Content-Type"))

	for _, header := range []map[string]string{
		{"Authorization": "Bearer stolen"},
		{"Cookie": "session=1"},
		{"X-Api-Key": "k"},
		{"Proxy-Authorization": "x"},
	} {
		_, err := f.call(map[string]any{"url": lanURL(srv.srv.URL) + "/items", "headers": header})
		require.Error(t, err, "%v is never sent", header)
		assert.Contains(t, err.Error(), "not allowed")
	}
	assert.Len(t, srv.requests(), 1, "refused headers never reach the server")
}

func TestHTTPRequestRefusesUnsafeURLsAndMethods(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	f := newHTTPFixture(t, []outbound.FetchException{srv.exceptionFor(t)})
	base := lanURL(srv.srv.URL)
	cases := []map[string]any{
		{"url": "file:///etc/passwd"},
		{"url": "ftp://" + strings.TrimPrefix(base, "http://") + "/x"},
		{"url": "http://user:secret@" + strings.TrimPrefix(base, "http://") + "/x"},
		{"url": ""},
		{"url": base + "/x", "method": "TRACE"},
		{"url": base + "/x", "method": "GET", "body": "not allowed on a get"},
		{"url": base + "/x", "max_bytes": 300000},
	}
	for _, args := range cases {
		_, err := f.call(args)
		require.Error(t, err, "%v must be refused", args)
	}
	assert.Zero(t, srv.hits.Load(), "a refused request is never sent")
}

// redirectPair is two hosts, start.example and landing.example, that both resolve to the loopback test server. Each has
// its own port: the dialer sends a connection to the server whose port the URL names, so the redirect really crosses
// from one host to the other, and both hosts are exceptions of the bot.
type redirectPair struct {
	start, landing *recordingServer
	startPort      int
	landingPort    int
	opts           []netguard.Option
}

// newRedirectPair starts the two servers and the network options that route each host to its server.
func newRedirectPair(t *testing.T, startHandler func(w http.ResponseWriter, r *http.Request), landingHandler func(w http.ResponseWriter, r *http.Request)) redirectPair {
	t.Helper()
	pair := redirectPair{
		start:   newRecordingServer(t, startHandler),
		landing: newRecordingServer(t, landingHandler),
	}
	pair.startPort = portOfServer(t, pair.start.srv.URL)
	pair.landingPort = portOfServer(t, pair.landing.srv.URL)
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "start.example" || host == "landing.example" {
			return []netip.Addr{lanAddress}, nil
		}
		return nil, fmt.Errorf("unexpected lookup of %s", host)
	}
	dial := func(ctx context.Context, network string, address string) (net.Conn, error) {
		_, portText, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		target := pair.start.srv.Listener.Addr().String()
		if portText == fmt.Sprint(pair.landingPort) {
			target = pair.landing.srv.Listener.Addr().String()
		}
		var d net.Dialer
		return d.DialContext(ctx, network, target)
	}
	pair.opts = []netguard.Option{netguard.WithLookup(lookup), netguard.WithDialer(dial)}
	return pair
}

// exceptions lists the two hosts of the pair as exceptions.
func (p redirectPair) exceptions() []outbound.FetchException {
	return []outbound.FetchException{{Host: "start.example", Port: p.startPort}, {Host: "landing.example", Port: p.landingPort}}
}

// startURL is the address of the first host.
func (p redirectPair) startURL(path string) string {
	return fmt.Sprintf("http://start.example:%d%s", p.startPort, path)
}

// landingURL is the address the first host redirects to.
func (p redirectPair) landingURL(path string) string {
	return fmt.Sprintf("http://landing.example:%d%s", p.landingPort, path)
}

func TestHTTPRequestNeverSendsHeadersOrBodyAcrossARedirect(t *testing.T) {
	var pair redirectPair
	pair = newRedirectPair(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, pair.landingURL("/done"), http.StatusTemporaryRedirect)
	}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("landed")) })
	f := newHTTPFixture(t, pair.exceptions(), pair.opts...)

	_, err := f.call(map[string]any{
		"method": "POST", "url": pair.startURL("/start"), "body": "payload",
		"headers": map[string]string{"Content-Type": "text/plain", "Accept": "text/plain"},
	})
	require.Error(t, err, "a 307 that would resend the body to another host is refused")
	assert.Contains(t, err.Error(), "redirect")
	assert.Zero(t, pair.landing.hits.Load(), "the other host never receives the body")
}

func TestHTTPRequestRedirectsCarryNoRequestHeaders(t *testing.T) {
	var pair redirectPair
	pair = newRedirectPair(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, pair.landingURL("/done"), http.StatusFound)
	}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("landed")) })
	f := newHTTPFixture(t, pair.exceptions(), pair.opts...)

	out, err := f.call(map[string]any{
		"url":     pair.startURL("/start"),
		"headers": map[string]string{"Accept": "text/plain", "Content-Type": "text/plain"},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "landed")
	require.Len(t, pair.landing.requests(), 1)
	landed := pair.landing.requests()[0]
	assert.Empty(t, landed.header.Get("Accept"), "headers the model set do not follow the redirect")
	assert.Empty(t, landed.header.Get("Content-Type"))
	assert.Empty(t, landed.header.Get("Referer"), "the referring address is not sent")
	assert.Empty(t, landed.header.Get("Authorization"))
	assert.Empty(t, landed.header.Get("Cookie"))
}

func TestHTTPRequestKeepsItsTypeAndAcceptOnASameHostRedirect(t *testing.T) {
	var pair redirectPair
	pair = newRedirectPair(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, pair.startURL("/done"), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("landed"))
	}, func(w http.ResponseWriter, _ *http.Request) {})
	f := newHTTPFixture(t, pair.exceptions(), pair.opts...)

	out, err := f.call(map[string]any{
		"url":     pair.startURL("/start"),
		"headers": map[string]string{"Accept": "text/plain", "Content-Type": "text/plain"},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "landed")
	require.Len(t, pair.start.requests(), 2)
	landed := pair.start.requests()[1]
	assert.Equal(t, "text/plain", landed.header.Get("Accept"), "Accept is kept on a same-host redirect")
	assert.Equal(t, "text/plain", landed.header.Get("Content-Type"), "Content-Type is kept on a same-host redirect")
}

func TestHTTPRequestDoesNotFollowARedirectThatWouldChangeTheMethod(t *testing.T) {
	var pair redirectPair
	pair = newRedirectPair(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, pair.landingURL("/done"), http.StatusSeeOther)
	}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("landed")) })
	f := newHTTPFixture(t, pair.exceptions(), pair.opts...)

	out, err := f.call(map[string]any{"method": "PUT", "url": pair.startURL("/start"), "body": "payload"})
	require.NoError(t, err)
	assert.Contains(t, out, "HTTP 303", "the 3xx is reported instead of a bodyless GET")
	assert.NotContains(t, out, "landed")
	assert.Zero(t, pair.landing.hits.Load(), "the redirect is not followed")
}

func TestHTTPRequestNeverResendsABodyOnAnHTTPSToHTTPDowngrade(t *testing.T) {
	landing := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("landed")) })
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://plain.example.com/done", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(secure.Close)
	// The client trusts the test certificate of the secure server, so the first hop completes its TLS handshake.
	certFile := filepath.Join(t.TempDir(), "cert.pem")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: secure.Certificate().Raw}), 0o600))
	t.Setenv("SSL_CERT_FILE", certFile)
	dial := func(ctx context.Context, network string, address string) (net.Conn, error) {
		target := secure.Listener.Addr().String()
		if strings.HasSuffix(address, ":80") {
			target = landing.srv.Listener.Addr().String()
		}
		var d net.Dialer
		return d.DialContext(ctx, network, target)
	}
	exceptions := []outbound.FetchException{{Host: "example.com", Port: 443}, {Host: "plain.example.com", Port: 80}}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "example.com" || host == "plain.example.com" {
			return []netip.Addr{lanAddress}, nil
		}
		return nil, fmt.Errorf("unexpected lookup of %s", host)
	}
	f := newHTTPFixture(t, exceptions, netguard.WithLookup(lookup), netguard.WithDialer(dial))

	_, err := f.call(map[string]any{"method": "POST", "url": "https://example.com/start", "body": "payload"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redirect")
	assert.Zero(t, landing.hits.Load(), "the http address never receives the body")
}

func TestHTTPRequestTreatsTheResponseAsUntrustedAndCapsIt(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("nothing here"))
		case "/big":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(strings.Repeat("a", 300<<10)))
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png"))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Set-Cookie", "session=secret")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})
	f := newHTTPFixture(t, []outbound.FetchException{srv.exceptionFor(t)})

	out, err := f.call(map[string]any{"url": lanURL(srv.srv.URL) + "/ok"})
	require.NoError(t, err)
	assert.Contains(t, out, `{"ok":true}`)
	assert.Contains(t, out, "untrusted", "the body is marked as untrusted data")
	assert.Contains(t, out, "200")
	assert.NotContains(t, out, "session=secret", "response cookies are not shown to the model")

	out, err = f.call(map[string]any{"url": lanURL(srv.srv.URL) + "/missing"})
	require.NoError(t, err, "a non-2xx answer is an answer, not a failure")
	assert.Contains(t, out, "404")
	assert.Contains(t, out, "nothing here")

	out, err = f.call(map[string]any{"url": lanURL(srv.srv.URL) + "/big"})
	require.NoError(t, err)
	assert.Contains(t, out, "truncated")
	assert.Less(t, len(out), 64<<10+1024, "the default cap is 64 KiB")

	out, err = f.call(map[string]any{"url": lanURL(srv.srv.URL) + "/image"})
	require.NoError(t, err, "a non-text answer keeps its status line instead of failing the call")
	assert.Contains(t, out, "HTTP 200")
	assert.Contains(t, out, "omitted")
	assert.Contains(t, out, "not text")
}

// portOfServer returns the port of an address or host:port text.
func portOfServer(t *testing.T, address string) int {
	t.Helper()
	address = strings.TrimPrefix(address, "http://")
	if i := strings.LastIndex(address, "/"); i >= 0 {
		address = address[:i]
	}
	_, portText, err := net.SplitHostPort(address)
	require.NoError(t, err)
	var port int
	_, err = fmt.Sscanf(portText, "%d", &port)
	require.NoError(t, err)
	return port
}

func TestHTTPRequestKeepsTheStatusWhenTheAnswerIsNotText(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("BINARYBODY"))
	})
	f := newHTTPFixture(t, []outbound.FetchException{srv.exceptionFor(t)})

	out, err := f.call(map[string]any{"method": "POST", "url": lanURL(srv.srv.URL) + "/upload", "body": "payload"})
	require.NoError(t, err, "a POST that succeeded does not look failed because its answer is not text")
	assert.Contains(t, out, "HTTP 201", "the status line is still the answer")
	assert.Contains(t, out, "omitted", "the model is told that the body was left out")
	assert.NotContains(t, out, "BINARYBODY")
}

func TestHTTPRequestKeepsTheStatusWhenTheBodyCannotBeRead(t *testing.T) {
	srv := newRecordingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()    // the status and the first bytes reach the client
		panic(http.ErrAbortHandler) // the connection breaks before the promised body ends
	})
	f := newHTTPFixture(t, []outbound.FetchException{srv.exceptionFor(t)})

	out, err := f.call(map[string]any{"method": "POST", "url": lanURL(srv.srv.URL) + "/upload", "body": "payload"})
	require.NoError(t, err, "a body that breaks mid-read keeps the status of the answer")
	assert.Contains(t, out, "HTTP 200")
	assert.Contains(t, out, "omitted")
}
