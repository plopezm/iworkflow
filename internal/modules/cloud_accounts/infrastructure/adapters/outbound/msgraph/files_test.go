package msgraph_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
)

const driveListJSON = `{"value":[{"id":"d1","name":"Carpeta","folder":{"childCount":1},"lastModifiedDateTime":"2026-12-20T09:00:00Z"},{"id":"f1","name":"notas.txt","size":5,"lastModifiedDateTime":"2026-12-26T10:00:00Z","file":{"mimeType":"text/plain"}}]}`

func TestFilesSearchEmptyQueryListsRecentFilesOnly(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, driveListJSON)
	})

	list, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", 4)
	require.NoError(t, err)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, "/v1.0/me/drive/root/children", reqs[0].URL.Path)
	assert.Equal(t, "200", reqs[0].URL.Query().Get("$top"), "drive pages have a fixed size")
	assert.Equal(t, "lastModifiedDateTime desc", reqs[0].URL.Query().Get("$orderby"))

	require.Len(t, list, 1, "folders are not files")
	assert.Equal(t, "f1", list[0].ID)
	assert.Equal(t, "notas.txt", list[0].Name)
	assert.Equal(t, "text/plain", list[0].MIMEType)
	assert.Equal(t, int64(5), list[0].Size)
	assert.False(t, list[0].Modified.IsZero())
}

func TestFilesSearchQuoteEscapesODataLiteral(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"value":[]}`)
	})

	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "it's a') or 1 eq 1 (", 2)
	require.NoError(t, err)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, "/v1.0/me/drive/root/search(q='it''s a'') or 1 eq 1 (')", reqs[0].URL.Path)
	assert.Len(t, reqs[0].URL.Query(), 2, "only $top and $select may be sent")
	assert.Equal(t, "200", reqs[0].URL.Query().Get("$top"))
}

func TestFilesSearchClampsLimit(t *testing.T) {
	cases := []struct {
		limit int
		want  string
	}{
		{0, "200"},
		{999, "200"},
	}
	for _, c := range cases {
		t.Run(strconv.Itoa(c.limit), func(t *testing.T) {
			rec := &recorder{}
			srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"value":[]}`)
			})
			_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", c.limit)
			require.NoError(t, err)
			assert.Equal(t, c.want, rec.all()[0].URL.Query().Get("$top"))
		})
	}
}

func TestFilesSearchMapsStatusesToDomainErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"unauthorized", http.StatusUnauthorized, cerrors.ErrUnauthorized},
		{"forbidden", http.StatusForbidden, cerrors.ErrUnauthorized},
		{"missing", http.StatusNotFound, cerrors.ErrNotFound},
		{"provider failure", http.StatusInternalServerError, cerrors.ErrProvider},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Secret", "hdr-secret")
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte("body-secret"))
			})
			_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "x", 1)
			require.ErrorIs(t, err, c.want)
			for _, leaked := range []string{"hdr-secret", "body-secret", "test-token"} {
				assert.NotContains(t, err.Error(), leaked)
			}
		})
	}
}

func TestFilesReadTextReturnsTextThroughAuthenticatedClient(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me/drive/items/f1":
			writeJSON(w, http.StatusOK, `{"id":"f1","name":"notas.txt","size":5,"lastModifiedDateTime":"2026-12-26T10:00:00Z","file":{"mimeType":"text/plain"}}`)
		case "/v1.0/me/drive/items/f1/content":
			_, _ = w.Write([]byte("hello"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	content, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "f1")
	require.NoError(t, err)
	assert.Equal(t, "hello", content.Text)
	assert.Equal(t, "f1", content.ID)
	assert.Equal(t, "notas.txt", content.Name)

	reqs := rec.all()
	require.Len(t, reqs, 2)
	assert.Equal(t, "Bearer test-token", reqs[1].Header.Get("Authorization"))
}

func TestFilesReadTextRefusesBinaryWithoutDownloading(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"id":"img","name":"a.png","size":10,"file":{"mimeType":"image/png"}}`)
	})

	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "img")
	assert.ErrorIs(t, err, cerrors.ErrNotText)
	assert.Len(t, rec.all(), 1, "the content must not be downloaded")
}

func TestFilesReadTextRefusesNULContent(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/content") {
			_, _ = w.Write([]byte("a\x00b"))
			return
		}
		writeJSON(w, http.StatusOK, `{"id":"f1","name":"a.txt","size":3,"file":{"mimeType":"text/plain"}}`)
	})

	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "f1")
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}

func TestFilesReadTextRefusesLargeFileBeforeDownloading(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"id":"big","name":"big.txt","size":`+strconv.Itoa(models.MaxTextBytes+1)+`,"file":{"mimeType":"text/plain"}}`)
	})

	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "big")
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	assert.Len(t, rec.all(), 1)
}

func TestFilesReadTextBoundsDownloadWhenSizeIsUnknown(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/content") {
			_, _ = w.Write([]byte(strings.Repeat("a", models.MaxTextBytes+1)))
			return
		}
		writeJSON(w, http.StatusOK, `{"id":"f1","name":"a.txt","file":{"mimeType":"text/plain"}}`)
	})

	_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").ReadText(context.Background(), "f1")
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestFilesReadTextMissingOrEmptyIDIsNotFound(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	files := msgraph.NewFiles(client, srv.URL+"/v1.0")

	_, err := files.ReadText(context.Background(), "")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	assert.Empty(t, rec.all())

	_, err = files.ReadText(context.Background(), "gone")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
}

func TestFilesUploadCreatesTextFileWithoutOverwrite(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusCreated, `{"id":"new1","name":"notas v2.txt","size":6,"lastModifiedDateTime":"2026-12-27T08:00:00Z","file":{"mimeType":"text/plain"}}`)
	})
	file, err := models.NewTextFile("notas v2.txt", "hola!\n")
	require.NoError(t, err)

	summary, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Upload(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, "new1", summary.ID)
	assert.Equal(t, "notas v2.txt", summary.Name)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPut, reqs[0].Method)
	assert.Equal(t, "/v1.0/me/drive/root:/"+url.PathEscape("notas v2.txt")+":/content", reqs[0].URL.EscapedPath())
	assert.Equal(t, "fail", reqs[0].URL.Query().Get("@microsoft.graph.conflictBehavior"))
	assert.True(t, strings.HasPrefix(reqs[0].Header.Get("Content-Type"), "text/plain"))
	assert.Equal(t, "hola!\n", reqs[0].Body)
}

func TestFilesUploadConflictIsRefusedNotOverwritten(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Secret", "hdr-secret")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte("body-secret"))
	})
	file, err := models.NewTextFile("notas.txt", "x")
	require.NoError(t, err)

	_, err = msgraph.NewFiles(client, srv.URL+"/v1.0").Upload(context.Background(), file)
	assert.ErrorIs(t, err, cerrors.ErrInvalidFile)
	assert.NotContains(t, err.Error(), "body-secret")
	assert.NotContains(t, err.Error(), "hdr-secret")
}

func TestFilesSearchFollowsNextPageUntilLimitIsFilled(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("$skiptoken") == "" {
			next := "https://" + r.Host + "/v1.0/me/drive/root/children?$skiptoken=s1"
			writeJSON(w, http.StatusOK, `{"value":[{"id":"d1","name":"A","folder":{}},{"id":"f1","name":"a.txt","file":{}}],"@odata.nextLink":"`+next+`"}`)
			return
		}
		writeJSON(w, http.StatusOK, `{"value":[{"id":"d2","name":"B","folder":{}},{"id":"f2","name":"b.txt","file":{}},{"id":"f3","name":"c.txt","file":{}}]}`)
	})

	list, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", 2)
	require.NoError(t, err)

	require.Len(t, list, 2)
	assert.Equal(t, "f1", list[0].ID)
	assert.Equal(t, "f2", list[1].ID)
	require.Len(t, rec.all(), 2, "the second page is requested only while the limit is not filled")
}

func TestFilesSearchRefusesNextLinkOutsideGraphHTTPS(t *testing.T) {
	cases := map[string]string{
		"other host": "https://evil.example.com/v1.0/me/drive/root/children?$skiptoken=s1",
		"plain http": "http://GRAPH_HOST/v1.0/me/drive/root/children?$skiptoken=s1",
	}
	for name, link := range cases {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{}
			srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
				next := strings.Replace(link, "GRAPH_HOST", r.Host, 1)
				writeJSON(w, http.StatusOK, `{"value":[{"id":"d1","name":"A","folder":{}}],"@odata.nextLink":"`+next+`"}`)
			})
			_, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
			require.ErrorIs(t, err, cerrors.ErrProvider)
			assert.Len(t, rec.all(), 1, "a refused next link is never requested")
		})
	}
}

func TestFilesSearchFailsWhenPageCapCutsSearchShort(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		next := "https://" + r.Host + "/v1.0/me/drive/root/children?$skiptoken=s"
		writeJSON(w, http.StatusOK, `{"value":[{"id":"d1","name":"A","folder":{}}],"@odata.nextLink":"`+next+`"}`)
	})

	list, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
	require.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Contains(t, err.Error(), "cut short")
	assert.Nil(t, list, "a cut-short search never returns a partial list")
	assert.Len(t, rec.all(), 25, "the search stops at the page cap")
}

func TestFilesSearchFillsLimitOnLastAllowedPage(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		if len(rec.all()) < 25 {
			next := "https://" + r.Host + "/v1.0/me/drive/root/children?$skiptoken=s"
			writeJSON(w, http.StatusOK, `{"value":[{"id":"d1","name":"A","folder":{}}],"@odata.nextLink":"`+next+`"}`)
			return
		}
		writeJSON(w, http.StatusOK, `{"value":[{"id":"f1","name":"a.txt","file":{}}]}`)
	})

	list, err := msgraph.NewFiles(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "f1", list[0].ID)
	assert.Len(t, rec.all(), 25)
}
