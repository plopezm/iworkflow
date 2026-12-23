package irelay

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testNow time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newIdentity(t *testing.T, name string) relayproto.Identity {
	t.Helper()
	id, err := relayproto.NewIdentity(name, testNow)
	require.NoError(t, err)
	return id
}

// testRoots returns one allowed root in a fresh temporary folder.
func testRoots(t *testing.T) Roots {
	t.Helper()
	roots, err := NewRoots([]string{realDir(t)})
	require.NoError(t, err)
	return roots
}

// startNode runs the node on a loopback ephemeral port with a fresh root. See startNodeIn.
func startNode(t *testing.T, node relayproto.Identity, masterFingerprint string) (string, func() error) {
	t.Helper()
	return startNodeIn(t, node, masterFingerprint, testRoots(t))
}

// startNodeIn runs the node on a loopback ephemeral port that works inside roots. It returns the base URL and an
// idempotent shutdown that cancels the context and waits for the server goroutine, which is owned by this helper.
func startNodeIn(t *testing.T, node relayproto.Identity, masterFingerprint string, roots Roots) (string, func() error) {
	t.Helper()
	return startNodeWith(t, node, masterFingerprint, roots, DefaultLimits())
}

// startNodeWith is startNodeIn with the given limits.
func startNodeWith(t *testing.T, node relayproto.Identity, masterFingerprint string, roots Roots, limits Limits) (string, func() error) {
	t.Helper()
	return startNodeWithHub(t, node, masterFingerprint, roots, limits, NewEventHub(discardLogger()))
}

// startNodeWithHub is startNodeWith serving the event stream of hub, the way cmd/irelay does.
func startNodeWithHub(t *testing.T, node relayproto.Identity, masterFingerprint string, roots Roots, limits Limits, hub *EventHub) (string, func() error) {
	t.Helper()
	return startNodeWithLogger(t, node, masterFingerprint, roots, limits, hub, discardLogger())
}

// startNodeWithLogger is startNodeWithHub logging to logger, so a test can read what the node logged. The options configure
// the node the way the command line does.
func startNodeWithLogger(t *testing.T, node relayproto.Identity, masterFingerprint string, roots Roots, limits Limits, hub *EventHub, logger *slog.Logger, opts ...Option) (string, func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ServeListener(ctx, ln, node, masterFingerprint, roots, limits, hub, logger, opts...)
	}()
	var once sync.Once
	var stopErr error
	shutdown := func() error {
		once.Do(func() {
			cancel()
			stopErr = <-done
		})
		return stopErr
	}
	t.Cleanup(func() {
		assert.NoError(t, shutdown())
	})
	return "https://" + ln.Addr().String(), shutdown
}

func TestNewHandlerAnswersTheHandshakeOnlyForTheRightVersion(t *testing.T) {
	node := newIdentity(t, "node-1")
	handler, err := NewHandler(node, testRoots(t), DefaultLimits(), NewEventHub(discardLogger()), discardLogger())
	require.NoError(t, err)

	tests := []struct {
		name       string
		path       string
		version    string
		wantStatus int
	}{
		{name: "matching version", path: relayproto.HelloPath, version: strconv.Itoa(relayproto.ProtocolVersion), wantStatus: http.StatusOK},
		{name: "previous version", path: relayproto.HelloPath, version: "1", wantStatus: http.StatusUpgradeRequired},
		{name: "other version", path: relayproto.HelloPath, version: "99", wantStatus: http.StatusUpgradeRequired},
		{name: "missing version", path: relayproto.HelloPath, version: "", wantStatus: http.StatusUpgradeRequired},
		{name: "unknown route", path: "/nope", version: "1", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.version != "" {
				req.Header.Set("Relay-Protocol-Version", tt.version)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestServeCompletesTheHandshakeWithThePinnedMaster(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	url, _ := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	hello, err := relayproto.Handshake(context.Background(), client, url)

	require.NoError(t, err)
	assert.Equal(t, relayproto.ProtocolVersion, hello.Version)
	assert.Equal(t, node.Fingerprint, hello.Fingerprint)
	assert.Equal(t, "node-1", hello.Name)
}

func TestServeRejectsClientsThatAreNotThePinnedMaster(t *testing.T) {
	master, node, stranger := newIdentity(t, "master"), newIdentity(t, "node-1"), newIdentity(t, "stranger")
	url, _ := startNode(t, node, master.Fingerprint)

	tests := []struct {
		name   string
		client relayproto.Identity
	}{
		{name: "another certificate", client: stranger},
		{name: "no certificate", client: relayproto.Identity{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := relayproto.NewClient(tt.client, node.Fingerprint)

			_, err := relayproto.Handshake(context.Background(), client, url)

			require.Error(t, err)
		})
	}
}

func TestServeReportsAProtocolVersionMismatch(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	url, _ := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	_, err := relayproto.HandshakeVersion(context.Background(), client, url, relayproto.ProtocolVersion+1)

	assert.ErrorContains(t, err, "protocol version")
}

func TestServeStopsListeningWhenTheContextIsCancelled(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	url, shutdown := startNode(t, node, master.Fingerprint)
	addr := strings.TrimPrefix(url, "https://")

	require.NoError(t, shutdown())

	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close() // the dial succeeded, so the probe is what failed the test
	}
	assert.Error(t, err, "the port must be closed after shutdown")
}

func TestServeLoadsTheIdentityAndReturnsWhenAlreadyCancelled(t *testing.T) {
	dataDir := t.TempDir()
	cfg := Config{
		Listen:            "127.0.0.1:0",
		DataDir:           dataDir,
		Roots:             []string{realDir(t)},
		MasterFingerprint: strings.Repeat("a", 64),
		Name:              "node-1",
		Limits:            DefaultLimits(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := Serve(ctx, cfg, NewEventHub(discardLogger()), discardLogger())

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(dataDir, "relay-cert.pem"))
	assert.FileExists(t, filepath.Join(dataDir, "relay-key.pem"))
}

// A node without an event hub would serve its event stream from nothing, so every constructor refuses a nil hub. Serve
// refuses it before it creates the identity or binds the port.
func TestServeRejectsANilEventHubBeforeListening(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "irelay")
	cfg := Config{
		Listen:            "127.0.0.1:0",
		DataDir:           dataDir,
		Roots:             []string{realDir(t)},
		MasterFingerprint: strings.Repeat("a", 64),
		Name:              "node-1",
		Limits:            DefaultLimits(),
	}

	err := Serve(context.Background(), cfg, nil, discardLogger())

	require.ErrorIs(t, err, ErrNoEventHub)
	_, statErr := os.Stat(dataDir)
	assert.ErrorIs(t, statErr, os.ErrNotExist, "nothing is created when the hub is missing")
}

// ServeListener refuses a nil hub and returns without serving, so the caller's listener is left for the caller to close.
func TestServeListenerRejectsANilEventHub(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close() //nolint:errcheck // the test owns the listener
	node := newIdentity(t, "node-1")

	err = ServeListener(context.Background(), ln, node, strings.Repeat("a", 64), testRoots(t), DefaultLimits(), nil, discardLogger())

	require.ErrorIs(t, err, ErrNoEventHub)
}

// NewHandler refuses a nil hub instead of mounting an event route that cannot answer.
func TestNewHandlerRejectsANilEventHub(t *testing.T) {
	handler, err := NewHandler(newIdentity(t, "node-1"), testRoots(t), DefaultLimits(), nil, discardLogger())

	require.ErrorIs(t, err, ErrNoEventHub)
	assert.Nil(t, handler)
}

func TestServeRejectsInvalidConfigBeforeListening(t *testing.T) {
	err := Serve(context.Background(), Config{Listen: "not-an-address"}, NewEventHub(discardLogger()), discardLogger())

	require.Error(t, err)
	assert.ErrorContains(t, err, "host:port")
}

func TestLoadIdentityReusesTheSameFingerprint(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "irelay")

	first, err := LoadIdentity(dir, "node-1", testNow)
	require.NoError(t, err)
	second, err := LoadIdentity(dir, "node-1", testNow)
	require.NoError(t, err)

	assert.Equal(t, first.Fingerprint, second.Fingerprint)
	_, statErr := os.Stat(dir)
	assert.NoError(t, statErr)
}
