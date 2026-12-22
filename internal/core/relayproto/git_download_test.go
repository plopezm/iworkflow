package relayproto_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// startDownloadNode serves the branch bundle route with handler over HTTP/2 and the pinned mutual TLS, as a node does, and
// returns its URL and the master's client.
func startDownloadNode(t *testing.T, handler http.HandlerFunc) (string, *http.Client) {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+relayproto.GitBranchBundlePath, handler)
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, relayproto.NewClient(master, node.Fingerprint)
}

// A node that speaks another protocol version answers 426 with its own version, and the download names both versions.
func TestDownloadBranchReportsAVersionMismatch(t *testing.T) {
	url, client := startDownloadNode(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = w.Write([]byte(`{"version":7,"name":"node-1"}`)) //nolint:errcheck // the test client reads it
	})

	var buf bytes.Buffer
	_, err := relayproto.DownloadBranch(t.Context(), client, url, relayproto.BranchBundleRequest{Path: "ws/task"}, &buf)
	var mismatch *relayproto.VersionMismatchError
	require.ErrorAs(t, err, &mismatch, "want a version mismatch, got %v", err)
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Local)
	assert.Equal(t, 7, mismatch.Remote)
	assert.Zero(t, buf.Len(), "no bundle bytes are taken from a refused download")
}

// A download is only meaningful with the head the bundle delivers, so an answer without a valid head is refused before any
// bundle byte is taken, whether the header is missing or is not a commit id.
func TestDownloadBranchRefusesAnAnswerWithoutAValidHead(t *testing.T) {
	tests := []struct {
		name string
		head string
	}{
		{name: "no head header"},
		{name: "a head that is not a commit id", head: "not-a-commit"},
		{name: "a short head", head: "abc123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, client := startDownloadNode(t, func(w http.ResponseWriter, _ *http.Request) {
				if tt.head != "" {
					w.Header().Set(relayproto.BranchHeadHeader, tt.head)
				}
				_, _ = w.Write([]byte("BUNDLE")) //nolint:errcheck // the test client reads it
			})

			var buf bytes.Buffer
			_, err := relayproto.DownloadBranch(t.Context(), client, url, relayproto.BranchBundleRequest{Path: "ws/task"}, &buf)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "no valid head")
			assert.Zero(t, buf.Len(), "no bundle bytes are taken without a valid head")
		})
	}
}

// A bundle cut short of its declared length is an error of the download, not a bundle that happens to be complete.
func TestDownloadBranchReportsATruncatedBody(t *testing.T) {
	head := strings.Repeat("a", 40)
	url, client := startDownloadNode(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(relayproto.BranchHeadHeader, head)
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("only a part")) //nolint:errcheck // the stream is cut after this write
	})

	var buf bytes.Buffer
	_, err := relayproto.DownloadBranch(t.Context(), client, url, relayproto.BranchBundleRequest{Path: "ws/task"}, &buf)
	require.Error(t, err, "a body cut short is not a complete bundle")
	assert.Contains(t, err.Error(), "receive the bundle")
}
