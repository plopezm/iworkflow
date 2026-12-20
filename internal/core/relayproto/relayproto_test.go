package relayproto_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var now time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func newIdentity(t *testing.T, name string) relayproto.Identity {
	t.Helper()
	id, err := relayproto.NewIdentity(name, now)
	require.NoError(t, err)
	return id
}

// startNode serves the handshake like irelay does: h2, mutual TLS and only the pinned master accepted.
func startNode(t *testing.T, node relayproto.Identity, masterFingerprint string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, relayproto.HelloHandler(node))
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, masterFingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func TestFingerprintIsStableLowercaseSHA256Hex(t *testing.T) {
	id := newIdentity(t, "master")
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), id.Fingerprint)
	assert.Equal(t, id.Fingerprint, relayproto.FingerprintOf(id.Cert.Certificate[0]))
	assert.NotEqual(t, id.Fingerprint, newIdentity(t, "other").Fingerprint)
}

func TestLoadOrCreateIdentityPersistsAndReusesTheKey(t *testing.T) {
	dir := t.TempDir()
	first, err := relayproto.LoadOrCreateIdentity(dir, "node", now)
	require.NoError(t, err)
	second, err := relayproto.LoadOrCreateIdentity(dir, "node", now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, first.Fingerprint, second.Fingerprint)
	if info, statErr := os.Stat(filepath.Join(dir, "relay-key.pem")); assert.NoError(t, statErr) {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

func TestLoadOrCreateIdentityRenewsAnExpiringCertificate(t *testing.T) {
	dir := t.TempDir()
	first, err := relayproto.LoadOrCreateIdentity(dir, "node", now)
	require.NoError(t, err)
	renewed, err := relayproto.LoadOrCreateIdentity(dir, "node", now.AddDate(5, 0, 0))
	require.NoError(t, err)
	assert.NotEqual(t, first.Fingerprint, renewed.Fingerprint)
}

func TestHandshakeOverHTTP2WithPinnedFingerprints(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	hello, err := relayproto.Handshake(context.Background(), client, srv.URL)

	require.NoError(t, err)
	assert.Equal(t, relayproto.ProtocolVersion, hello.Version)
	assert.Equal(t, node.Fingerprint, hello.Fingerprint)
	assert.Equal(t, "node", hello.Name)
}

func TestHandshakeRejectsANodeWithAnUnexpectedCertificate(t *testing.T) {
	master, node, impostor := newIdentity(t, "master"), newIdentity(t, "node"), newIdentity(t, "impostor")
	srv := startNode(t, impostor, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	_, err := relayproto.Handshake(context.Background(), client, srv.URL)

	require.Error(t, err)
	assert.ErrorIs(t, err, relayproto.ErrFingerprintMismatch)
}

func TestNodeRejectsAMasterThatIsNotPinned(t *testing.T) {
	master, node, stranger := newIdentity(t, "master"), newIdentity(t, "node"), newIdentity(t, "stranger")
	var reached atomic.Int32
	mux := http.NewServeMux()
	hello := relayproto.HelloHandler(node)
	mux.HandleFunc(relayproto.HelloPath, func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		hello.ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	client := relayproto.NewClient(stranger, node.Fingerprint)

	_, err := relayproto.Handshake(context.Background(), client, srv.URL)

	// TLS 1.3 lets the client finish its handshake before the node checks the client certificate, so the refusal
	// reaches the master in several forms (the certificate alert, a reset connection, a connection that could not be
	// established). The wording is not the contract; refusing the stranger is: the call fails and the hello handler
	// is never reached.
	require.Error(t, err)
	assert.Zero(t, reached.Load(), "an unpinned master never reaches the hello handler")
}

func TestNodeRejectsAClientWithoutCertificate(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(relayproto.Identity{}, node.Fingerprint)

	_, err := relayproto.Handshake(context.Background(), client, srv.URL)

	require.Error(t, err)
}

func TestHandshakeReportsAProtocolVersionMismatchClearly(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	_, err := relayproto.HandshakeVersion(context.Background(), client, srv.URL, relayproto.ProtocolVersion+1)

	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch))
	assert.Equal(t, relayproto.ProtocolVersion+1, mismatch.Local)
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Remote)
	assert.Contains(t, err.Error(), "protocol version")
}

func TestHandshakeFailsWhenTheServerDoesNotSpeakHTTP2(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, relayproto.HelloHandler(node))
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.TLS.NextProtos = nil
	srv.StartTLS()
	t.Cleanup(srv.Close)
	client := relayproto.NewClient(master, node.Fingerprint)

	_, err := relayproto.Handshake(context.Background(), client, srv.URL)

	assert.ErrorIs(t, err, relayproto.ErrNotHTTP2)
}

func TestHandshakeKeepsTheVersionDiagnosisWhenTheBodyIsNotJSON(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	mux := http.NewServeMux()
	mux.HandleFunc(relayproto.HelloPath, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upgrade required", http.StatusUpgradeRequired)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	_, err := relayproto.Handshake(context.Background(), relayproto.NewClient(master, node.Fingerprint), srv.URL)

	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch))
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Local)
	assert.Zero(t, mismatch.Remote)
}

func TestHandshakeReportsTheStatusOfAnUnexpectedAnswer(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	_, err := relayproto.Handshake(context.Background(), relayproto.NewClient(master, node.Fingerprint), srv.URL)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unexpected status 404")
}

// previousProtocolVersion is the version before the heartbeat contract of the event stream. A peer of that version and
// a peer of this one must not talk to each other: each side refuses the other at the handshake or at the first route.
const previousProtocolVersion int = 1

// startPreviousVersionNode serves an answer of a node of the previous version: every request gets 426 with that version.
func startPreviousVersionNode(t *testing.T, master relayproto.Identity, node relayproto.Identity) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = w.Write([]byte(`{"version":1,"name":"node","fingerprint":"` + node.Fingerprint + `"}`))
	}))
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

// A master of the previous version is refused by a node of this one at the handshake, with both versions in the error.
func TestHandshakeRefusesThePreviousVersionClearly(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := startNode(t, node, master.Fingerprint)
	client := relayproto.NewClient(master, node.Fingerprint)

	_, err := relayproto.HandshakeVersion(context.Background(), client, srv.URL, previousProtocolVersion)

	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch), "the node must refuse the previous version, got %v", err)
	assert.Equal(t, previousProtocolVersion, mismatch.Local)
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Remote)
	assert.ErrorContains(t, err, "update the older one")
}

// A master of this version that meets a node of the previous one reports the mismatch with both versions.
func TestHandshakeReportsAPreviousVersionNodeClearly(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := startPreviousVersionNode(t, master, node)

	_, err := relayproto.Handshake(context.Background(), relayproto.NewClient(master, node.Fingerprint), srv)

	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch))
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Local)
	assert.Equal(t, previousProtocolVersion, mismatch.Remote)
	assert.ErrorContains(t, err, "update the older one")
}

// The event stream opened against a node of the previous version reports the version mismatch, not a generic 426.
func TestOpenEventsReportsAVersionMismatchClearly(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startPreviousVersionNode(t, master, node)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, relayproto.EventIdleTimeout)

	assert.Nil(t, stream)
	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch), "got %v", err)
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Local)
	assert.Equal(t, previousProtocolVersion, mismatch.Remote)
}

// The terminal opened against a node of the previous version reports the version mismatch, like the event stream.
func TestOpenTerminalReportsAVersionMismatchClearly(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startPreviousVersionNode(t, master, node)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	terminal, err := relayproto.OpenTerminal(ctx, relayproto.NewClient(master, node.Fingerprint), url, relayproto.TerminalOpen{Path: "ws", Rows: 24, Cols: 80})

	assert.Nil(t, terminal)
	var mismatch *relayproto.VersionMismatchError
	require.True(t, errors.As(err, &mismatch), "got %v", err)
	assert.Equal(t, previousProtocolVersion, mismatch.Remote)
}
