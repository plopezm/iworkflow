package google_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
)

const (
	driveList   = "/drive/v3/files"
	driveUpload = "/upload/drive/v3/files"
	driveMeta   = `{"id":"f1","name":"notas ñ.txt","mimeType":"text/plain","size":"12","modifiedTime":"2026-01-02T03:04:05Z"}`
)

func driveFileJSON(id string, mimeType string, size string) string {
	return `{"id":"` + id + `","name":"` + id + `.txt","mimeType":"` + mimeType + `","size":"` + size + `","modifiedTime":"2026-01-02T03:04:05Z"}`
}

func TestFilesSearchEscapesQuery(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  string
	}{
		{"plain", "budget", `(name contains 'budget' or fullText contains 'budget') and trashed = false`},
		{"quote and backslash", "it's \\ \"x\"", `(name contains 'it\'s \\ "x"' or fullText contains 'it\'s \\ "x"') and trashed = false`},
		{"quote injection", "x' or name contains '", `(name contains 'x\' or name contains \'' or fullText contains 'x\' or name contains \'') and trashed = false`},
		{"trailing backslash", `a\`, `(name contains 'a\\' or fullText contains 'a\\') and trashed = false`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, `{"files":[]}`) })
			_, err := google.NewFiles(srv.Client(), srv.URL).Search(context.Background(), c.query, 5)
			require.NoError(t, err)
			reqs := rec.all()
			require.Len(t, reqs, 1)
			assert.Equal(t, driveList, reqs[0].Path)
			assert.Equal(t, c.want, reqs[0].Query.Get("q"))
			assert.False(t, reqs[0].Query.Has("orderBy"), "Drive rejects orderBy together with fullText")
		})
	}
}

func TestFilesSearchEmptyQueryListsRecentFilesAndClampsLimit(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, `{"files":[]}`) })
	_, err := google.NewFiles(srv.Client(), srv.URL).Search(context.Background(), "", 999)
	require.NoError(t, err)
	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, "trashed = false", reqs[0].Query.Get("q"))
	assert.Equal(t, "modifiedTime desc", reqs[0].Query.Get("orderBy"))
	assert.Equal(t, "50", reqs[0].Query.Get("pageSize"))
	assert.Contains(t, reqs[0].Query.Get("fields"), "files(id")
}

func TestFilesSearchMapsFiles(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, `{"files":[`+driveMeta+`,{"id":"d1","name":"Doc","mimeType":"application/vnd.google-apps.document","modifiedTime":"2026-01-03T00:00:00Z"}]}`)
	})
	got, err := google.NewFiles(srv.Client(), srv.URL).Search(context.Background(), "notas", 0)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "f1", got[0].ID)
	assert.Equal(t, "notas ñ.txt", got[0].Name)
	assert.Equal(t, "text/plain", got[0].MIMEType)
	assert.Equal(t, int64(12), got[0].Size)
	assert.True(t, got[0].Modified.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	assert.Equal(t, int64(0), got[1].Size, "documents have no size")
}

func TestFilesReadText(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") == "media" {
			_, _ = io.WriteString(w, "hola ñ")
			return
		}
		reply(w, http.StatusOK, driveMeta)
	})
	got, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "f1")
	require.NoError(t, err)
	assert.Equal(t, "f1", got.ID)
	assert.Equal(t, "notas ñ.txt", got.Name)
	assert.Equal(t, "hola ñ", got.Text)
	reqs := rec.all()
	require.Len(t, reqs, 2)
	assert.Equal(t, "/drive/v3/files/f1", reqs[1].Path)
	assert.Equal(t, "media", reqs[1].Query.Get("alt"))
}

func TestFilesReadExportsGoogleDocuments(t *testing.T) {
	cases := []struct {
		name       string
		mimeType   string
		exportType string
	}{
		{"document as plain text", "application/vnd.google-apps.document", "text/plain"},
		{"sheet as csv", "application/vnd.google-apps.spreadsheet", "text/csv"},
		{"slides as plain text", "application/vnd.google-apps.presentation", "text/plain"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() == "/drive/v3/files/g1/export" {
					_, _ = io.WriteString(w, "contenido exportado")
					return
				}
				reply(w, http.StatusOK, driveFileJSON("g1", c.mimeType, ""))
			})
			got, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "g1")
			require.NoError(t, err)
			assert.Equal(t, "contenido exportado", got.Text)
			reqs := rec.all()
			require.Len(t, reqs, 2)
			assert.Equal(t, c.exportType, reqs[1].Query.Get("mimeType"))
		})
	}
}

func TestFilesReadRejectsNonTextContent(t *testing.T) {
	cases := []struct {
		name     string
		mimeType string
		media    []byte
		requests int
	}{
		{"folder has no text", "application/vnd.google-apps.folder", nil, 1},
		{"binary bytes", "application/octet-stream", []byte{0x00, 0x01, 0xff, 0xfe}, 2},
		{"invalid utf-8", "text/plain", []byte{0xff, 0xfe, 'a'}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("alt") == "media" {
					_, _ = w.Write(c.media)
					return
				}
				reply(w, http.StatusOK, driveFileJSON("b1", c.mimeType, "4"))
			})
			_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "b1")
			assert.ErrorIs(t, err, cerrors.ErrNotText)
			assert.Len(t, rec.all(), c.requests)
		})
	}
}

func TestFilesReadTooLarge(t *testing.T) {
	t.Run("size reported by metadata is refused before download", func(t *testing.T) {
		srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			reply(w, http.StatusOK, driveFileJSON("big", "text/plain", "2000000"))
		})
		_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
		assert.Len(t, rec.all(), 1)
	})
	t.Run("google document storage size is not refused before export", func(t *testing.T) {
		srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() == "/drive/v3/files/g1/export" {
				_, _ = io.WriteString(w, "contenido")
				return
			}
			reply(w, http.StatusOK, driveFileJSON("g1", "application/vnd.google-apps.document", "2000000"))
		})
		got, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "g1")
		require.NoError(t, err)
		assert.Equal(t, "contenido", got.Text)
		assert.Len(t, rec.all(), 2)
	})
	t.Run("body above the cap without a reported size", func(t *testing.T) {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("alt") == "media" {
				_, _ = io.WriteString(w, strings.Repeat("a", models.MaxTextBytes+1))
				return
			}
			reply(w, http.StatusOK, driveFileJSON("big", "text/plain", ""))
		})
		_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "big")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
	t.Run("export above the cap", func(t *testing.T) {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() == "/drive/v3/files/g1/export" {
				_, _ = io.WriteString(w, strings.Repeat("a", models.MaxTextBytes+1))
				return
			}
			reply(w, http.StatusOK, driveFileJSON("g1", "application/vnd.google-apps.document", ""))
		})
		_, err := google.NewFiles(srv.Client(), srv.URL).ReadText(context.Background(), "g1")
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
}

func TestFilesReadEscapesIDAndRejectsEmpty(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	files := google.NewFiles(srv.Client(), srv.URL)

	_, err := files.ReadText(context.Background(), "a/b")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, driveList+"/a%2Fb", reqs[0].Path)

	_, err = files.ReadText(context.Background(), "")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	assert.Len(t, rec.all(), 1, "an empty id must not list the drive")
}

// relatedParts splits a multipart/related body into its metadata and its content.
func relatedParts(t *testing.T, contentType string, body []byte) (string, string, string) {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(contentType)
	require.NoError(t, err)
	require.Equal(t, "multipart/related", mediaType)
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])

	metaPart, err := reader.NextPart()
	require.NoError(t, err)
	meta, err := io.ReadAll(metaPart)
	require.NoError(t, err)

	contentPart, err := reader.NextPart()
	require.NoError(t, err)
	content, err := io.ReadAll(contentPart)
	require.NoError(t, err)
	return string(meta), contentPart.Header.Get("Content-Type"), string(content)
}

func TestFilesUploadCreatesNewTextFile(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, `{"id":"f9","name":"nota ñ.txt","mimeType":"text/plain","size":"9","modifiedTime":"2026-01-02T03:04:05Z"}`)
	})
	file, err := models.NewTextFile("nota ñ.txt", "contenido")
	require.NoError(t, err)

	got, err := google.NewFiles(srv.Client(), srv.URL).Upload(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, "f9", got.ID)
	assert.Equal(t, "nota ñ.txt", got.Name)
	assert.Equal(t, int64(9), got.Size)

	reqs := rec.all()
	require.Len(t, reqs, 1, "an upload is a single create, with no lookup and no update of an existing file")
	assert.Equal(t, http.MethodPost, reqs[0].Method)
	assert.Equal(t, driveUpload, reqs[0].Path)
	assert.Equal(t, "multipart", reqs[0].Query.Get("uploadType"))
	assert.True(t, strings.HasPrefix(reqs[0].CType, "multipart/related; boundary="), reqs[0].CType)

	meta, contentType, content := relatedParts(t, reqs[0].CType, reqs[0].Body)
	var parsed struct {
		Name     string `json:"name"`
		MIMEType string `json:"mimeType"`
	}
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, "nota ñ.txt", parsed.Name)
	assert.Equal(t, "text/plain", parsed.MIMEType)
	assert.Equal(t, "text/plain; charset=UTF-8", contentType)
	assert.Equal(t, "contenido", content)
}

func TestFilesErrorsMapToDomain(t *testing.T) {
	const secret = "token-SECRETO-456"
	insufficient := `{"error":{"code":403,"message":"` + secret + `","errors":[{"reason":"insufficientPermissions"}]}}`
	cases := []struct {
		name   string
		status int
		body   string
		call   func(ctx context.Context, f outbound.Files) error
		want   error
	}{
		{"search 401", http.StatusUnauthorized, secret, searchCall, cerrors.ErrUnauthorized},
		{"search 403 without permission", http.StatusForbidden, insufficient, searchCall, cerrors.ErrUnauthorized},
		{"search 500", http.StatusInternalServerError, secret, searchCall, cerrors.ErrProvider},
		{"upload 403 without permission", http.StatusForbidden, insufficient, uploadCall, cerrors.ErrUnauthorized},
		{"upload 404", http.StatusNotFound, secret, uploadCall, cerrors.ErrNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Leak", secret)
				reply(w, c.status, c.body)
			})
			err := c.call(context.Background(), google.NewFiles(srv.Client(), srv.URL))
			assert.ErrorIs(t, err, c.want)
			assert.NotContains(t, err.Error(), secret)
		})
	}
}

func searchCall(ctx context.Context, f outbound.Files) error {
	_, err := f.Search(ctx, "x", 1)
	return err
}

func uploadCall(ctx context.Context, f outbound.Files) error {
	file, _ := models.NewTextFile("a.txt", "x")
	_, err := f.Upload(ctx, file)
	return err
}

func TestFilesDefaultBaseURL(t *testing.T) {
	tr := &fakeTransport{}
	_, err := google.NewFiles(&http.Client{Transport: tr}, "").Search(context.Background(), "", 1)
	require.NoError(t, err)
	require.NotNil(t, tr.got)
	assert.Equal(t, "https", tr.got.Scheme)
	assert.Equal(t, "www.googleapis.com", tr.got.Host)
	assert.Equal(t, driveList, tr.got.Path)
}
