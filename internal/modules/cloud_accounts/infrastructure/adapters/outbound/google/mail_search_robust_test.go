package google_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
)

// threeMessages answers the listing with m1, m2 and m3. A message in failing answers with its status; the others
// return a metadata summary.
func threeMessages(failing map[string]int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		if path == gmailList {
			reply(w, http.StatusOK, `{"messages":[{"id":"m1"},{"id":"m2"},{"id":"m3"}]}`)
			return
		}
		id := strings.TrimPrefix(path, gmailList+"/")
		if status, ok := failing[id]; ok {
			reply(w, status, `{"error":{"errors":[{"reason":"failed"}]}}`)
			return
		}
		reply(w, http.StatusOK, `{"id":"`+id+`","snippet":"s","internalDate":"1767225600000",`+
			`"payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"`+id+`"}]}}`)
	}
}

func TestMailSearchSkipsMessagesThatFailToFetch(t *testing.T) {
	cases := []struct {
		name   string
		status int
	}{
		{"deleted between the listing and the fetch", http.StatusNotFound},
		{"another provider failure", http.StatusInternalServerError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, threeMessages(map[string]int{"m2": c.status}))
			got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
			require.NoError(t, err)
			require.Len(t, got, 2, "the message that failed is skipped, the rest are kept")
			assert.Equal(t, "m1", got[0].ID)
			assert.Equal(t, "m3", got[1].ID)
		})
	}
}

func TestMailSearchFailsWhenEveryMessageFails(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"all deleted", http.StatusNotFound, cerrors.ErrNotFound},
		{"all provider failures", http.StatusInternalServerError, cerrors.ErrProvider},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, threeMessages(map[string]int{"m1": c.status, "m2": c.status, "m3": c.status}))
			got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
			assert.Nil(t, got)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestMailSearchStillStopsOnUnauthorizedOrCancellation(t *testing.T) {
	t.Run("unauthorized returns the error and no partial list", func(t *testing.T) {
		srv, _ := newServer(t, threeMessages(map[string]int{"m2": http.StatusUnauthorized}))
		got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
		assert.Nil(t, got)
		assert.ErrorIs(t, err, cerrors.ErrUnauthorized)
	})
	t.Run("cancellation returns the error and no partial list", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() == gmailList+"/m2" {
				cancel()
				<-r.Context().Done()
				return
			}
			threeMessages(nil)(w, r)
		})
		got, err := google.NewMail(srv.Client(), srv.URL).Search(ctx, "", 10)
		assert.Nil(t, got)
		assert.ErrorIs(t, err, context.Canceled)
	})
}
