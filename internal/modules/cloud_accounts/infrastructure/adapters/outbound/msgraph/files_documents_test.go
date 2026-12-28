package msgraph_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext/doctexttest"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
)

const docxMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// documentItem is the Graph item of a file of the given type and size.
func documentItem(id string, mime string, size string) string {
	return `{"id":"` + id + `","name":"` + id + `","size":` + size + `,"lastModifiedDateTime":"2026-12-26T10:00:00Z","file":{"mimeType":"` + mime + `"}}`
}

func TestFilesReadTextExtractsDocumentText(t *testing.T) {
	cases := []struct {
		name string
		mime string
		data []byte
		want string
	}{
		{"docx", docxMIME, doctexttest.DOCX(t, doctexttest.Para("Primera")+doctexttest.Para("Segunda")), "Primera\nSegunda"},
		{"pdf", "application/pdf", doctexttest.PDF(t, "BT /F1 12 Tf (Hola PDF) Tj ET"), "Hola PDF"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/content") {
					_, _ = w.Write(c.data)
					return
				}
				writeJSON(w, http.StatusOK, documentItem("d1", c.mime, strconv.Itoa(len(c.data))))
			})
			content, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "d1")
			require.NoError(t, err)
			assert.Equal(t, c.want, content.Text)
			assert.Equal(t, c.mime, content.MIMEType)
		})
	}
}

func TestFilesReadTextRefusesDocumentsOverTheDownloadCap(t *testing.T) {
	t.Run("size reported by metadata is refused before download", func(t *testing.T) {
		rec := &recorder{}
		srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, documentItem("big", docxMIME, strconv.Itoa(doctext.MaxFileBytes+1)))
		})
		_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
		assert.Len(t, rec.all(), 1, "the document must not be downloaded")
	})
	t.Run("download is bounded when the size is unknown", func(t *testing.T) {
		srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/content") {
				_, _ = w.Write(make([]byte, doctext.MaxFileBytes+1))
				return
			}
			writeJSON(w, http.StatusOK, `{"id":"big","name":"big","file":{"mimeType":"application/pdf"}}`)
		})
		_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
}

func TestFilesReadTextRefusesDocumentThatIsNotReadable(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/content") {
			_, _ = w.Write([]byte("%PDF-1.4 truncated"))
			return
		}
		writeJSON(w, http.StatusOK, documentItem("d1", "application/pdf", "18"))
	})
	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "d1")
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}
