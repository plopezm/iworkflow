package ews

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The recipients read has its own budget: when it runs out, the messages already found are returned without recipients,
// and the result says so. It does not wait for the caller's context.
func TestSearchReturnsItsResultsWhenTheRecipientsReadOutlastsItsBudget(t *testing.T) {
	t.Parallel()
	items := messageXML("AAMk-1", "Plan", "ana@contoso.com", "2026-12-26T09:30:00Z")
	search := respondSearch(items, nil)
	release := make(chan struct{})
	f := newEWS(t, func(doc *xmlNode) (int, string) {
		if doc.find("GetItem") != nil {
			<-release
			return http.StatusOK, ""
		}
		return search(doc)
	}, nil)
	t.Cleanup(func() { close(release) })
	m, ok := NewMail(f.srv.Client(), f.endpoint()).(*mail)
	require.True(t, ok)
	m.recipientsBudget = 50 * time.Millisecond

	got, err := m.Search(context.Background(), "", 5)

	require.NoError(t, err, "the recipients read ran out of its own budget, which is not an error of the search")
	require.Len(t, got.Messages, 1)
	assert.Equal(t, "AAMk-1", got.Messages[0].ID)
	assert.Equal(t, "Plan", got.Messages[0].Subject)
	assert.Empty(t, got.Messages[0].To)
	assert.True(t, got.RecipientsUnread)
}

// A caller that cancels during the recipients read gets an error, not a result that looks complete.
func TestSearchFailsWhenTheCallerCancelsDuringTheRecipientsRead(t *testing.T) {
	t.Parallel()
	items := messageXML("AAMk-1", "Plan", "ana@contoso.com", "2026-12-26T09:30:00Z")
	search := respondSearch(items, nil)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	release := make(chan struct{})
	f := newEWS(t, func(doc *xmlNode) (int, string) {
		if doc.find("GetItem") != nil {
			cancel()
			<-release
			return http.StatusOK, ""
		}
		return search(doc)
	}, nil)
	t.Cleanup(func() { close(release) })

	got, err := NewMail(f.srv.Client(), f.endpoint()).Search(ctx, "", 5)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, got.Messages)
}
