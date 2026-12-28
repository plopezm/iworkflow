package google_test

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
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
)

const docxMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

func TestFilesReadExtractsDocumentText(t *testing.T) {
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
			srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("alt") == "media" {
					_, _ = w.Write(c.data)
					return
				}
				reply(w, http.StatusOK, driveFileJSON("d1", c.mime, strconv.Itoa(len(c.data))))
			})
			got, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "d1")
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Text)
			assert.Equal(t, c.mime, got.MIMEType)
			reqs := rec.all()
			require.Len(t, reqs, 2)
			assert.Equal(t, "media", reqs[1].Query.Get("alt"))
		})
	}
}

func TestFilesReadDocumentsUseTheDocumentCapNotTheTextCap(t *testing.T) {
	// A 2 MB PDF is past the 1 MiB text cap but well inside the 10 MiB document cap.
	pdf := doctexttest.PDF(t, "BT (x) Tj ET"+strings.Repeat(" ", 2<<20))
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") == "media" {
			_, _ = w.Write(pdf)
			return
		}
		reply(w, http.StatusOK, driveFileJSON("d1", "application/pdf", strconv.Itoa(len(pdf))))
	})
	got, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "d1")
	require.NoError(t, err)
	assert.Equal(t, "x", got.Text)
}

func TestFilesReadRefusesDocumentsOverTheDownloadCap(t *testing.T) {
	t.Run("size reported by metadata is refused before download", func(t *testing.T) {
		srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			reply(w, http.StatusOK, driveFileJSON("big", docxMIME, strconv.Itoa(doctext.MaxFileBytes+1)))
		})
		_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
		assert.Len(t, rec.all(), 1)
	})
	t.Run("download is bounded when metadata under-reports the size", func(t *testing.T) {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("alt") == "media" {
				_, _ = w.Write(make([]byte, doctext.MaxFileBytes+1))
				return
			}
			reply(w, http.StatusOK, driveFileJSON("big", docxMIME, "1"))
		})
		_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
}

func TestFilesReadRefusesDocumentThatIsNotReadable(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") == "media" {
			_, _ = w.Write([]byte("not a zip archive"))
			return
		}
		reply(w, http.StatusOK, driveFileJSON("d1", docxMIME, "17"))
	})
	_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "d1")
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}
