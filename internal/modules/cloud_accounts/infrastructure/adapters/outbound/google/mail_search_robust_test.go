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

// listingOf answers the listing with the ids, in order. A message in failing answers with its status; the others
// return a metadata summary.
func listingOf(ids []string, failing map[string]int) http.HandlerFunc {
	refs := make([]string, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, `{"id":"`+id+`"}`)
	}
	listing := `{"messages":[` + strings.Join(refs, ",") + `]}`
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		if path == gmailList {
			reply(w, http.StatusOK, listing)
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

// threeMessages answers the listing with m1, m2 and m3.
func threeMessages(failing map[string]int) http.HandlerFunc {
	return listingOf([]string{"m1", "m2", "m3"}, failing)
}

// fetchedMessages counts the metadata reads of messages, not the listing.
func fetchedMessages(reqs []recorded) int {
	count := 0
	for _, req := range reqs {
		if strings.HasPrefix(req.Path, gmailList+"/") {
			count++
		}
	}
	return count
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
			require.Len(t, got.Messages, 2, "the message that failed is skipped, the rest are kept")
			assert.Equal(t, "m1", got.Messages[0].ID)
			assert.Equal(t, "m3", got.Messages[1].ID)
			assert.Equal(t, 1, got.Omitted, "the message that failed to load is counted as left out")
			assert.True(t, got.Incomplete(), "a search that left messages out says so")
		})
	}
}

func TestMailSearchIsCompleteWhenNothingIsLeftOut(t *testing.T) {
	srv, _ := newServer(t, threeMessages(nil))
	got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
	require.NoError(t, err)
	assert.Len(t, got.Messages, 3)
	assert.Equal(t, 0, got.Omitted)
	assert.False(t, got.Incomplete())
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
			assert.Empty(t, got.Messages)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

// Several provider failures in a row mean the provider is down: the search stops there and counts the rest as left out,
// instead of fetching each remaining message.
func TestMailSearchStopsAfterConsecutiveProviderFailures(t *testing.T) {
	ids := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7", "m8", "m9", "m10"}
	srv, rec := newServer(t, listingOf(ids, map[string]int{"m2": http.StatusInternalServerError, "m3": http.StatusInternalServerError, "m4": http.StatusInternalServerError}))

	got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)

	require.NoError(t, err)
	require.Len(t, got.Messages, 1)
	assert.Equal(t, "m1", got.Messages[0].ID)
	assert.Equal(t, 9, got.Omitted, "m2 to m4 failed and the six after them were never fetched")
	assert.Equal(t, 4, fetchedMessages(rec.all()), "the search stops at the third consecutive failure")
}

// A message that loads again resets the count, so failures that are not consecutive do not stop the search.
func TestMailSearchKeepsFetchingWhenFailuresAreNotConsecutive(t *testing.T) {
	ids := []string{"m1", "m2", "m3", "m4", "m5", "m6"}
	srv, rec := newServer(t, listingOf(ids, map[string]int{"m2": http.StatusInternalServerError, "m4": http.StatusInternalServerError, "m6": http.StatusInternalServerError}))

	got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)

	require.NoError(t, err)
	require.Len(t, got.Messages, 3)
	assert.Equal(t, 3, got.Omitted)
	assert.Equal(t, 6, fetchedMessages(rec.all()), "every message is fetched")
}

func TestMailSearchStillStopsOnUnauthorizedOrCancellation(t *testing.T) {
	t.Run("unauthorized returns the error and no partial list", func(t *testing.T) {
		srv, _ := newServer(t, threeMessages(map[string]int{"m2": http.StatusUnauthorized}))
		got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
		assert.Empty(t, got.Messages)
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
		assert.Empty(t, got.Messages)
		assert.ErrorIs(t, err, context.Canceled)
	})
}
