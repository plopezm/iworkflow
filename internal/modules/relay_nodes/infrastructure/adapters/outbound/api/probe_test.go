package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/api"
)

var now time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func identity(t *testing.T, name string) relayproto.Identity {
	t.Helper()
	id, err := relayproto.NewIdentity(name, now)
	require.NoError(t, err)
	return id
}

func startNode(t *testing.T, handler http.Handler, node relayproto.Identity, master relayproto.Identity) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, handler)
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func nodeFor(t *testing.T, srv *httptest.Server, fingerprint string) models.Node {
	t.Helper()
	address := srv.Listener.Addr().String()
	node, err := models.NewNode("n1", "box", address, fingerprint, true, now)
	require.NoError(t, err)
	return node
}

func TestProbeReportsAnOnlineNode(t *testing.T) {
	master, node := identity(t, "master"), identity(t, "node")
	srv := startNode(t, relayproto.HelloHandler(node), node, master)

	status := api.NewProbe(master).Probe(context.Background(), nodeFor(t, srv, node.Fingerprint))

	assert.Equal(t, models.Status{NodeID: "n1", State: models.StateOnline}, status)
}

func TestProbeReportsAnUntrustedNodeWhenTheCertificateIsNotThePinnedOne(t *testing.T) {
	master, node, impostor := identity(t, "master"), identity(t, "node"), identity(t, "impostor")
	srv := startNode(t, relayproto.HelloHandler(impostor), impostor, master)

	status := api.NewProbe(master).Probe(context.Background(), nodeFor(t, srv, node.Fingerprint))

	assert.Equal(t, models.StateUntrusted, status.State)
}

func TestProbeReportsAnIncompatibleNode(t *testing.T) {
	master, node := identity(t, "master"), identity(t, "node")
	old := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = w.Write([]byte(`{"version":0}`))
	})
	srv := startNode(t, old, node, master)

	status := api.NewProbe(master).Probe(context.Background(), nodeFor(t, srv, node.Fingerprint))

	assert.Equal(t, models.StateIncompatible, status.State)
	assert.Contains(t, status.Detail, "protocol version")
}

func TestProbeReportsAnUnreachableNodeAsOffline(t *testing.T) {
	master, node := identity(t, "master"), identity(t, "node")
	srv := startNode(t, relayproto.HelloHandler(node), node, master)
	target := nodeFor(t, srv, node.Fingerprint)
	srv.Close()

	status := api.NewProbe(master).Probe(context.Background(), target)

	assert.Equal(t, models.StateOffline, status.State)
	assert.NotEmpty(t, status.Detail)
}

func TestProbeReportsAMasterThatTheNodeDoesNotTrustAsOffline(t *testing.T) {
	master, node, stranger := identity(t, "master"), identity(t, "node"), identity(t, "stranger")
	srv := startNode(t, relayproto.HelloHandler(node), node, master)

	status := api.NewProbe(stranger).Probe(context.Background(), nodeFor(t, srv, node.Fingerprint))

	assert.Equal(t, models.StateOffline, status.State)
}
