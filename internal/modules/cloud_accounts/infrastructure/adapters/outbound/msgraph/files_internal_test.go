package msgraph

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

// The download host is only reachable through newFiles, which takes the plain downloader so a test can trust its
// TLS certificate. NewFiles uses the same code path with the production downloader.

type bearer struct {
	base http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer test-token")
	return b.base.RoundTrip(clone)
}

func writeJSONBody(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestReadTextDownloadFollowsRedirectWithoutCredentials(t *testing.T) {
	var (
		mu         sync.Mutex
		downloadH  http.Header
		downloadQ  string
		downloaded bool
	)
	download := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		downloadH, downloadQ, downloaded = r.Header.Clone(), r.URL.RawQuery, true
		mu.Unlock()
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(download.Close)

	graph := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me/drive/items/f1":
			writeJSONBody(w, `{"id":"f1","name":"a.txt","size":5,"file":{"mimeType":"text/plain"}}`)
		case "/v1.0/me/drive/items/f1/content":
			http.Redirect(w, r, download.URL+"/dl/f1?tempauth=secret", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(graph.Close)

	client := graph.Client()
	client.Transport = bearer{base: client.Transport}
	files := newFiles(client, graph.URL+"/v1.0", download.Client())

	content, err := files.ReadText(context.Background(), "f1")
	require.NoError(t, err)
	assert.Equal(t, "hello", content.Text)

	mu.Lock()
	defer mu.Unlock()
	require.True(t, downloaded, "the pre-authenticated URL must be followed")
	assert.Equal(t, "tempauth=secret", downloadQ)
	assert.Empty(t, downloadH.Get("Authorization"), "the credential must never reach the download host")
}

func TestReadTextRefusesPlainHTTPDownload(t *testing.T) {
	var hits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(plain.Close)

	graph := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.0/me/drive/items/f1" {
			writeJSONBody(w, `{"id":"f1","name":"a.txt","size":5,"file":{"mimeType":"text/plain"}}`)
			return
		}
		http.Redirect(w, r, plain.URL+"/dl/f1", http.StatusFound)
	}))
	t.Cleanup(graph.Close)

	files := newFiles(graph.Client(), graph.URL+"/v1.0", graph.Client())
	_, err := files.ReadText(context.Background(), "f1")
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Zero(t, hits.Load(), "a non-https download location must not be fetched")
}

func TestReadTextDownloadDoesNotFollowFurtherRedirects(t *testing.T) {
	var hits atomic.Int32
	final := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(final.Close)

	download := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+"/x", http.StatusFound)
	}))
	t.Cleanup(download.Close)

	graph := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.0/me/drive/items/f1" {
			writeJSONBody(w, `{"id":"f1","name":"a.txt","size":5,"file":{"mimeType":"text/plain"}}`)
			return
		}
		http.Redirect(w, r, download.URL+"/dl", http.StatusFound)
	}))
	t.Cleanup(graph.Close)

	files := newFiles(graph.Client(), graph.URL+"/v1.0", download.Client())
	_, err := files.ReadText(context.Background(), "f1")
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Zero(t, hits.Load())
}
