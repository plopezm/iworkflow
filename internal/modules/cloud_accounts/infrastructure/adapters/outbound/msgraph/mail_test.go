package msgraph_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
)

const messageListJSON = `{"value":[{"id":"m1","subject":"Hola","bodyPreview":"prev","receivedDateTime":"2026-12-26T10:00:00Z","from":{"emailAddress":{"address":"ana@example.com","name":"Ana"}},"toRecipients":[{"emailAddress":{"address":"bot@example.com"}}]}]}`

func newOutgoing(t *testing.T, to, cc, bcc []string, subject, body string) models.OutgoingMail {
	t.Helper()
	msg, err := models.NewOutgoingMail(to, cc, bcc, subject, body)
	require.NoError(t, err)
	return msg
}

func TestMailSearchEmptyQueryListsNewestMessages(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, messageListJSON)
	})

	list, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "  ", 5)
	require.NoError(t, err)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodGet, reqs[0].Method)
	assert.Equal(t, "/v1.0/me/messages", reqs[0].URL.Path)
	assert.Equal(t, "5", reqs[0].URL.Query().Get("$top"))
	assert.Equal(t, "receivedDateTime desc", reqs[0].URL.Query().Get("$orderby"))
	assert.False(t, reqs[0].URL.Query().Has("$search"))

	require.Len(t, list.Messages, 1)
	assert.False(t, list.Incomplete())
	assert.True(t, time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC).Equal(list.Messages[0].Date))
	assert.Equal(t, "m1", list.Messages[0].ID)
	assert.Equal(t, "ana@example.com", list.Messages[0].From)
	assert.Equal(t, []string{"bot@example.com"}, list.Messages[0].To)
	assert.Equal(t, "Hola", list.Messages[0].Subject)
	assert.Equal(t, "prev", list.Messages[0].Snippet)
}

func TestMailSearchQuoteCannotAddRequestOptions(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"value":[]}`)
	})

	_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "budget\" OR from:x&$top=999\r\n", 3)
	require.NoError(t, err)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	q := reqs[0].URL.Query()
	assert.Equal(t, `"budget OR from:x&$top=999"`, q.Get("$search"))
	assert.Equal(t, "3", q.Get("$top"))
	assert.False(t, q.Has("$orderby"))
	assert.Len(t, q, 3, "only $search, $top and $select may be sent")
}

func TestMailSearchClampsLimit(t *testing.T) {
	cases := []struct {
		limit int
		want  string
	}{
		{0, "1"},
		{-7, "1"},
		{500, strconv.Itoa(models.MaxSearchResults)},
	}
	for _, c := range cases {
		t.Run(strconv.Itoa(c.limit), func(t *testing.T) {
			rec := &recorder{}
			srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"value":[]}`)
			})
			_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "", c.limit)
			require.NoError(t, err)
			assert.Equal(t, c.want, rec.all()[0].URL.Query().Get("$top"))
		})
	}
}

func TestMailReadAsPlainTextWithEscapedID(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"id":"a/b c?x=1","subject":"S","bodyPreview":"p","receivedDateTime":"2026-12-26T10:00:00Z","from":{"emailAddress":{"address":"ana@example.com"}},"toRecipients":[],"ccRecipients":[{"emailAddress":{"address":"cc@example.com"}}],"body":{"contentType":"text","content":"hola mundo"}}`)
	})

	msg, err := msgraph.NewMail(client, srv.URL+"/v1.0").Read(context.Background(), "a/b c?x=1")
	require.NoError(t, err)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, "/v1.0/me/messages/"+url.PathEscape("a/b c?x=1"), reqs[0].URL.EscapedPath())
	assert.Equal(t, `outlook.body-content-type="text"`, reqs[0].Header.Get("Prefer"))
	assert.Contains(t, reqs[0].URL.Query().Get("$select"), "body")
	assert.Equal(t, "hola mundo", msg.Body)
	assert.Equal(t, []string{"cc@example.com"}, msg.Cc)
	assert.Equal(t, "ana@example.com", msg.From)
}

func TestMailReadRefusesBodyAboveLimit(t *testing.T) {
	payload, err := json.Marshal(map[string]any{
		"id":   "m1",
		"body": map[string]string{"contentType": "text", "content": strings.Repeat("x", models.MaxTextBytes+1)},
	})
	require.NoError(t, err)
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, string(payload))
	})

	_, err = msgraph.NewMail(client, srv.URL+"/v1.0").Read(context.Background(), "m1")
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestMailReadEmptyIDIsNotFoundWithoutRequest(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{}`)
	})

	_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Read(context.Background(), "")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	assert.Empty(t, rec.all())
}

func TestMailCreateDraftPostsPlainTextMessage(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusCreated, `{"id":"draft-1"}`)
	})
	msg := newOutgoing(t, []string{"ana@example.com"}, []string{"cc@example.com"}, nil, "Hola", "cuerpo")

	id, err := msgraph.NewMail(client, srv.URL+"/v1.0").CreateDraft(context.Background(), msg)
	require.NoError(t, err)
	assert.Equal(t, "draft-1", id)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].Method)
	assert.Equal(t, "/v1.0/me/messages", reqs[0].URL.Path)
	var sent wireMessage
	require.NoError(t, json.Unmarshal([]byte(reqs[0].Body), &sent))
	assert.Equal(t, "Hola", sent.Subject)
	assert.Equal(t, "Text", sent.Body.ContentType)
	assert.Equal(t, "cuerpo", sent.Body.Content)
	assert.Equal(t, []string{"ana@example.com"}, addresses(sent.ToRecipients))
	assert.Equal(t, []string{"cc@example.com"}, addresses(sent.CcRecipients))
	assert.Empty(t, sent.BccRecipients)
}

func TestMailSendPostsMessageAndSavesToSentItems(t *testing.T) {
	rec := &recorder{}
	srv, client := newGraph(t, rec, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	msg := newOutgoing(t, []string{"ana@example.com"}, nil, []string{"hidden@example.com"}, "Hola", "cuerpo")

	require.NoError(t, msgraph.NewMail(client, srv.URL+"/v1.0").Send(context.Background(), msg))

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].Method)
	assert.Equal(t, "/v1.0/me/sendMail", reqs[0].URL.Path)
	var sent struct {
		Message         wireMessage `json:"message"`
		SaveToSentItems bool        `json:"saveToSentItems"`
	}
	require.NoError(t, json.Unmarshal([]byte(reqs[0].Body), &sent))
	assert.True(t, sent.SaveToSentItems)
	assert.Equal(t, []string{"ana@example.com"}, addresses(sent.Message.ToRecipients))
	assert.Equal(t, []string{"hidden@example.com"}, addresses(sent.Message.BccRecipients))
	assert.Equal(t, "cuerpo", sent.Message.Body.Content)
}

func TestMailStatusesMapToDomainErrorsWithoutBodiesOrHeaders(t *testing.T) {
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
			_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
			require.ErrorIs(t, err, c.want)
			for _, leaked := range []string{"hdr-secret", "body-secret", "test-token"} {
				assert.NotContains(t, err.Error(), leaked)
			}
		})
	}
}

func TestMailDoesNotFollowRedirectsWithCredentials(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, messageListJSON)
	}))
	t.Cleanup(other.Close)
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusTemporaryRedirect)
	})

	_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.Zero(t, hits.Load(), "the credential must not follow a redirect")
}

func TestMailRefusesInsecureOrMissingClient(t *testing.T) {
	_, err := msgraph.NewMail(&http.Client{}, "http://graph.example.com/v1.0").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)

	_, err = msgraph.NewMail(nil, "https://graph.example.com/v1.0").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
}
