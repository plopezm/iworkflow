package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// localServer is a local server running this test binary as the fake server, in dir.
func localServer(t *testing.T, id string, extra ...models.MCPEnvVar) models.MCPServer {
	t.Helper()
	env := append([]models.MCPEnvVar{{Name: fakeServerEnv, Value: "stdio"}}, extra...)
	server, err := models.NewMCPServer(id, "b1", models.MCPServerSpec{
		Name: "Fake", Kind: models.MCPLocal, Enabled: true, Command: os.Args[0], Env: env,
	})
	require.NoError(t, err)
	return server
}

// remoteServer is a remote server at url with the token.
func remoteServer(t *testing.T, url string, token string) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer("mcp_remote", "b1", models.MCPServerSpec{
		Name: "Remote", Kind: models.MCPRemote, Enabled: true, URL: url, Token: token,
	})
	require.NoError(t, err)
	return server
}

// httpFake serves the fake server over streamable HTTP, and records the Authorization header of the last request.
type httpFake struct {
	mu       sync.Mutex
	authSeen string
	hits     int
}

func (f *httpFake) handler() http.Handler {
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return fakeServer() }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.authSeen = r.Header.Get("Authorization")
		f.hits++
		f.mu.Unlock()
		inner.ServeHTTP(w, r)
	})
}

func (f *httpFake) seen() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.authSeen, f.hits
}

// ownAt is the address of a test server, as the app's own address.
func ownAt(t *testing.T, server *httptest.Server) netip.AddrPort {
	t.Helper()
	parsed := netip.MustParseAddrPort(strings.TrimPrefix(server.URL, "http://"))
	return parsed
}

func TestRemoteServerListsAndCallsWithTheTokenInTheHeader(t *testing.T) {
	fake := &httpFake{}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	// The app's own address is another port: the remote server is still reachable.
	client := NewClient(netip.MustParseAddrPort("127.0.0.1:1"))
	server := remoteServer(t, srv.URL+"/mcp", "tok-abc")

	tools, err := client.ListTools(context.Background(), server, outbound.MCPRun{})
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}
	assert.True(t, names["echo"] && names["spawn"], "the fake server's tools are listed")

	out, err := client.CallTool(context.Background(), server, outbound.MCPRun{}, "echo", []byte(`{"text":"hi"}`))
	require.NoError(t, err)
	assert.Equal(t, "hi", out)
	auth, _ := fake.seen()
	assert.Equal(t, "Bearer tok-abc", auth, "a bare token is sent as a bearer credential in Authorization")
}

func TestRemoteServerRefusesTheAppsOwnAddress(t *testing.T) {
	fake := &httpFake{}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	client := NewClient(ownAt(t, srv))

	_, err := client.ListTools(context.Background(), remoteServer(t, srv.URL+"/mcp", ""), outbound.MCPRun{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "own")
	_, hits := fake.seen()
	assert.Zero(t, hits, "the app's own address is not reached")
}

func TestRemoteServerRefusesRedirects(t *testing.T) {
	target := &httpFake{}
	targetSrv := httptest.NewServer(target.handler())
	t.Cleanup(targetSrv.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/mcp", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	client := NewClient()
	_, err := client.ListTools(context.Background(), remoteServer(t, redirector.URL+"/mcp", "tok-abc"), outbound.MCPRun{})
	require.Error(t, err)
	_, hits := target.seen()
	assert.Zero(t, hits, "a redirect to another address is not followed, so the token never goes there")
}

func TestRemoteCallEndsAtTheContextDeadline(t *testing.T) {
	fake := &httpFake{}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	client := NewClient()

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := client.CallTool(ctx, remoteServer(t, srv.URL+"/mcp", ""), outbound.MCPRun{}, "slow", []byte(`{}`))
	require.Error(t, err)
	assert.Less(t, time.Since(started), 6*time.Second)
}

func TestLocalServerListsAndCallsTools(t *testing.T) {
	client := NewClient()
	server := localServer(t, "mcp_fake")

	tools, err := client.ListTools(context.Background(), server, inFolder(t.TempDir()))
	require.NoError(t, err)
	require.NotEmpty(t, tools)
	out, err := client.CallTool(context.Background(), server, inFolder(t.TempDir()), "echo", []byte(`{"text":"hello"}`))
	require.NoError(t, err)
	assert.Equal(t, "hello", out)
}

func TestLocalServerGetsOnlyItsDeclaredEnvironment(t *testing.T) {
	t.Setenv("APP_SECRET_FOR_TEST", "app-secret-789")
	client := NewClient()
	server := localServer(t, "mcp_fake", models.MCPEnvVar{Name: "DECLARED", Value: "yes"})

	out, err := client.CallTool(context.Background(), server, inFolder(t.TempDir()), "env", []byte(`{}`))
	require.NoError(t, err)
	assert.NotContains(t, out, "APP_SECRET_FOR_TEST", "the app's environment is not given to a server")
	assert.NotContains(t, out, "app-secret-789")
	assert.Contains(t, out, "DECLARED=yes", "the declared values are given")
}

func TestLocalServerRunsInItsOwnFolder(t *testing.T) {
	client := NewClient()
	dir := t.TempDir()
	want, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)

	out, err := client.CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(dir), "cwd", []byte(`{}`))
	require.NoError(t, err)
	got, err := filepath.EvalSymlinks(out)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestLocalArgumentsAreNotInterpretedByAShell(t *testing.T) {
	server, err := models.NewMCPServer("mcp_fake", "b1", models.MCPServerSpec{
		Name: "Fake", Kind: models.MCPLocal, Enabled: true, Command: os.Args[0],
		Args: []string{"a;b", "$(echo hi)"},
		Env:  []models.MCPEnvVar{{Name: fakeServerEnv, Value: "stdio"}},
	})
	require.NoError(t, err)
	out, err := NewClient().CallTool(context.Background(), server, inFolder(t.TempDir()), "argv", []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, "a;b|$(echo hi)", out, "the arguments reach the command as they are, never through a shell")
}

func TestLocalServerIsKilledWithItsProcessGroup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the process state is read from /proc")
	}
	client := NewClient()
	out, err := client.CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "spawn", []byte(`{}`))
	require.NoError(t, err)
	pid, err := strconv.Atoi(out)
	require.NoError(t, err)

	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	assert.False(t, processAlive(pid), "the child started by the server dies with the call")
}

// processAlive reports whether pid runs: a zombie has exited and does not count.
func processAlive(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	return !strings.Contains(string(stat), ") Z ")
}

func TestLocalServerCallEndsAtTheContextDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := NewClient().CallTool(ctx, localServer(t, "mcp_fake"), inFolder(t.TempDir()), "slow", []byte(`{}`))
	require.Error(t, err)
	assert.Less(t, time.Since(started), 8*time.Second)
}

func TestLocalResultIsBounded(t *testing.T) {
	out, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "huge", []byte(`{}`))
	require.NoError(t, err)
	assert.Less(t, len(out), 100<<10, "a result of 300 KiB is cut")
	assert.Contains(t, out, "truncated")
}

func TestLocalToolErrorIsReported(t *testing.T) {
	_, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "fail", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad input")
}

func TestLocalServerThatCannotStartFailsWithoutHanging(t *testing.T) {
	server, err := models.NewMCPServer("mcp_missing", "b1", models.MCPServerSpec{
		Name: "Missing", Kind: models.MCPLocal, Enabled: true, Command: filepath.Join(t.TempDir(), "no-such-binary"),
	})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = NewClient().ListTools(ctx, server, inFolder(t.TempDir()))
	require.Error(t, err)
}

// A child that keeps the server's stderr open does not stall the teardown: the wait for the server's output is bounded.
func TestLocalServerWhoseChildKeepsStderrDoesNotStallTheCall(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the child is started in its own session with Linux's syscall")
	}
	started := time.Now()
	out, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "orphan", []byte(`{}`))
	elapsed := time.Since(started)
	require.NoError(t, err)
	pid, err := strconv.Atoi(out)
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	assert.Less(t, elapsed, 15*time.Second, "the teardown waits a bounded time for the server's stderr, not for its child")
}

// An answer over the frame limit is not read, and the error says the tool may have run, so the caller does not repeat a write.
func TestLocalOversizedAnswerSaysTheToolMayHaveRun(t *testing.T) {
	_, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "bigger", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the tool may have run")
}

// A call that fails while the server writes to its stderr reports what it wrote, with the server's secrets removed.
func TestLocalCallFailureReportsTheStderrWithoutSecrets(t *testing.T) {
	server := localServer(t, "mcp_fake", models.MCPEnvVar{Name: "FAKE_TOKEN", Value: "s3cret-value-789"})
	_, err := NewClient().CallTool(context.Background(), server, inFolder(t.TempDir()), "crash", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "fatal:")
	assert.Contains(t, err.Error(), "[redacted]")
	assert.NotContains(t, err.Error(), "s3cret-value-789")
}

// A secret that starts in the kept head of a local server's stderr and is cut at the head limit is not shown in part.
func TestLocalCallFailureDoesNotShowASecretCutAtTheStderrLimit(t *testing.T) {
	server := localServer(t, "mcp_fake", models.MCPEnvVar{Name: "FAKE_TOKEN", Value: "s3cret-value-789"})
	_, err := NewClient().CallTool(context.Background(), server, inFolder(t.TempDir()), "pad-crash", []byte(`{}`))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "s3cret", "no part of the secret is shown, even when the server cut it at the head limit")
}

// A server that answers a call with a JSON-RPC error did not run the tool, and the error says so.
func TestLocalCallAnsweredWithAnErrorSaysTheToolDidNotRun(t *testing.T) {
	_, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "no-such-tool", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not run")
	assert.NotContains(t, err.Error(), "may have run")
}

// Arguments that are not JSON are refused before the server is started or the request is sent.
func TestLocalCallWithArgumentsThatAreNotJSONIsNotSent(t *testing.T) {
	_, err := NewClient().CallTool(context.Background(), localServer(t, "mcp_fake"), inFolder(t.TempDir()), "echo", []byte(`{"text":`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not sent")
	assert.NotContains(t, err.Error(), "may have run")
}
