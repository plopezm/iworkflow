package msgraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext/doctexttest"
)

// A document is downloaded through the same redirect protections as text: the pre-authenticated URL is followed by
// the plain downloader and the credential never reaches the download host.
func TestReadTextDocumentDownloadFollowsRedirectWithoutCredentials(t *testing.T) {
	pdf := doctexttest.PDF(t, "BT (Hola PDF) Tj ET")
	var (
		mu         sync.Mutex
		downloadH  http.Header
		downloaded bool
	)
	download := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		downloadH, downloaded = r.Header.Clone(), true
		mu.Unlock()
		_, _ = w.Write(pdf)
	}))
	t.Cleanup(download.Close)

	graph := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me/drive/items/f1":
			writeJSONBody(w, `{"id":"f1","name":"a.pdf","size":`+strconv.Itoa(len(pdf))+`,"file":{"mimeType":"application/pdf"}}`)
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
	assert.Equal(t, "Hola PDF", content.Text)

	mu.Lock()
	defer mu.Unlock()
	require.True(t, downloaded, "the pre-authenticated URL must be followed")
	assert.Empty(t, downloadH.Get("Authorization"), "the credential must never reach the download host")
}
