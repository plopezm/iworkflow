package google_test

import (
	"context"
	"encoding/json"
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

const gmailList = "/gmail/v1/users/me/messages"

func leaf(mimeType string, data string) map[string]any {
	return map[string]any{"mimeType": mimeType, "body": map[string]any{"size": len(data), "data": b64(data)}}
}

func withCharset(part map[string]any, charset string) map[string]any {
	part["headers"] = []map[string]string{hdr("Content-Type", part["mimeType"].(string)+"; charset="+charset)}
	return part
}

func multipartPart(mimeType string, parts ...map[string]any) map[string]any {
	return map[string]any{"mimeType": mimeType, "parts": parts}
}

// fullMessage is a Gmail full-format message whose payload is the given part tree.
func fullMessage(t *testing.T, id string, payload map[string]any) string {
	t.Helper()
	existing, _ := payload["headers"].([]map[string]string)
	payload["headers"] = append(existing,
		hdr("From", "Ana <ana@example.com>"),
		hdr("To", "bob@example.com"),
		hdr("Cc", "cc@example.com"),
		hdr("Subject", "Asunto"),
	)
	return jsonOf(t, map[string]any{"id": id, "snippet": "fragmento", "internalDate": "1767225600000", "payload": payload})
}

func gmailSearchHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.EscapedPath() {
	case gmailList:
		reply(w, http.StatusOK, `{"messages":[{"id":"m1","threadId":"t1"},{"id":"m2","threadId":"t2"}]}`)
	case gmailList + "/m1":
		reply(w, http.StatusOK, `{"id":"m1","snippet":"primer fragmento","internalDate":"1767225600000","payload":{"mimeType":"multipart/mixed","headers":[`+
			`{"name":"From","value":"Ana <ana@example.com>"},`+
			`{"name":"To","value":"Bob <bob@example.com>, carla@example.com"},`+
			`{"name":"Subject","value":"=?UTF-8?Q?Informe_=C3=B1?="}]}}`)
	case gmailList + "/m2":
		reply(w, http.StatusOK, `{"id":"m2","snippet":"segundo","internalDate":"1767225600000","payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"Plano"}]}}`)
	default:
		http.NotFound(w, r)
	}
}

func TestMailSearchMapsMessagesAndClampsLimit(t *testing.T) {
	cases := []struct {
		name  string
		limit int
		want  string
	}{
		{"zero is one", 0, "1"},
		{"negative is one", -4, "1"},
		{"above the cap is capped", 999, "50"},
		{"in range is kept", 7, "7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, rec := newServer(t, gmailSearchHandler)
			_, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "from:ana", c.limit)
			require.NoError(t, err)
			reqs := rec.all()
			require.NotEmpty(t, reqs)
			assert.Equal(t, gmailList, reqs[0].Path)
			assert.Equal(t, c.want, reqs[0].Query.Get("maxResults"))
			assert.Equal(t, "from:ana", reqs[0].Query.Get("q"))
		})
	}
}

func TestMailSearchReturnsSummaries(t *testing.T) {
	srv, _ := newServer(t, gmailSearchHandler)
	got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "", 10)
	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
	assert.False(t, got.Incomplete())

	assert.Equal(t, "m1", got.Messages[0].ID)
	assert.Equal(t, "Ana <ana@example.com>", got.Messages[0].From)
	assert.Equal(t, []string{"Bob <bob@example.com>", "carla@example.com"}, got.Messages[0].To)
	assert.Equal(t, "Informe ñ", got.Messages[0].Subject)
	assert.Equal(t, "primer fragmento", got.Messages[0].Snippet)
	assert.True(t, got.Messages[0].Date.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), got.Messages[0].Date.String())
	assert.Equal(t, "Plano", got.Messages[1].Subject)
}

func TestMailSearchEmptyQueryOmitsQAndEmptyListIsEmpty(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, `{"resultSizeEstimate":0}`)
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Search(context.Background(), "  ", 5)
	require.NoError(t, err)
	assert.Empty(t, got.Messages)
	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.False(t, reqs[0].Query.Has("q"))
}

func TestMailReadPrefersPlainText(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", multipartPart("multipart/alternative",
			withCharset(leaf("text/html", "<p>Hola <b>html</b></p>"), "UTF-8"),
			withCharset(leaf("text/plain", "Hola en texto"), "UTF-8"),
		)))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "Hola en texto", got.Body)
	assert.Equal(t, "Asunto", got.Subject)
	assert.Equal(t, []string{"cc@example.com"}, got.Cc)
	assert.Equal(t, "full", rec.all()[0].Query.Get("format"))
}

func TestMailReadStripsHTMLWhenNoPlainPart(t *testing.T) {
	html := `<html><head><style>p{color:red}</style></head><body><script>x()</script>` +
		`<p>Hola &amp; adiós</p><p>Línea 2</p><!-- oculto --></body></html>`
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", withCharset(leaf("text/html", html), "UTF-8")))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "Hola & adiós\nLínea 2", strings.TrimSpace(got.Body))
	for _, leak := range []string{"script", "color:red", "oculto", "<p>"} {
		assert.NotContains(t, got.Body, leak)
	}
}

func TestMailReadSkipsAttachments(t *testing.T) {
	attachment := leaf("text/plain", "SECRETO-ADJUNTO")
	attachment["filename"] = "secreto.txt"
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", multipartPart("multipart/mixed",
			withCharset(leaf("text/plain", "cuerpo"), "UTF-8"),
			attachment,
		)))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "cuerpo", got.Body)
}

func TestMailReadFetchesAttachmentBackedBody(t *testing.T) {
	part := withCharset(map[string]any{"mimeType": "text/plain", "body": map[string]any{"size": 12, "attachmentId": "att/1"}}, "UTF-8")
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() == gmailList+"/m1/attachments/att%2F1" {
			reply(w, http.StatusOK, `{"size":12,"data":"`+b64("cuerpo largo")+`"}`)
			return
		}
		reply(w, http.StatusOK, fullMessage(t, "m1", part))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "cuerpo largo", got.Body)
	reqs := rec.all()
	require.Len(t, reqs, 2)
	assert.Equal(t, gmailList+"/m1/attachments/att%2F1", reqs[1].Path)
}

func TestMailReadSkipsAttachedMessageChildren(t *testing.T) {
	eml := multipartPart("message/rfc822", leaf("text/plain", "SECRETO-EML"))
	eml["filename"] = "fwd.eml"
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", multipartPart("multipart/mixed", eml)))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Empty(t, got.Body)
}

func TestMailReadDecodesLatin1Charset(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", withCharset(leaf("text/plain", "caf\xe9"), "ISO-8859-1")))
	})
	got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "café", got.Body)
}

func TestMailReadTooLarge(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, fullMessage(t, "m1", leaf("text/plain", strings.Repeat("a", models.MaxTextBytes+1))))
	})
	_, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestMailReadRejectsOversizedResponse(t *testing.T) {
	huge := `{"id":"m1","payload":{"mimeType":"text/plain","body":{"data":"` + strings.Repeat("A", 9<<20) + `"}}}`
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, huge)
	})
	_, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	assert.ErrorIs(t, err, cerrors.ErrProvider)
}

func TestMailReadEscapesIDAndRejectsEmpty(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mail := google.NewMail(srv.Client(), srv.URL)

	_, err := mail.Read(context.Background(), "a/b c?x")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, gmailList+"/a%2Fb%20c%3Fx", reqs[0].Path)

	_, err = mail.Read(context.Background(), "")
	assert.ErrorIs(t, err, cerrors.ErrNotFound)
	assert.Len(t, rec.all(), 1, "an empty id must not list the mailbox")
}

// decodedJSON reads the raw field of a Gmail draft or send body.
func rawField(t *testing.T, body []byte) string {
	t.Helper()
	var sent struct {
		Raw     string `json:"raw"`
		Message struct {
			Raw string `json:"raw"`
		} `json:"message"`
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	if sent.Raw != "" {
		return sent.Raw
	}
	return sent.Message.Raw
}

func outgoing(t *testing.T) models.OutgoingMail {
	t.Helper()
	message, err := models.NewOutgoingMail(
		[]string{"bob@example.com"}, []string{"cc@example.com"}, []string{"hidden@example.com"},
		"Informe ñ", "Hola\nmundo ñ")
	require.NoError(t, err)
	return message
}

func assertBuiltMessage(t *testing.T, raw string) {
	t.Helper()
	header, subject, body := decodeRaw(t, raw)
	assert.Equal(t, "bob@example.com", header.Get("To"))
	assert.Equal(t, "cc@example.com", header.Get("Cc"))
	assert.Equal(t, "hidden@example.com", header.Get("Bcc"))
	assert.Equal(t, "1.0", header.Get("MIME-Version"))
	assert.Equal(t, "text/plain; charset=UTF-8", header.Get("Content-Type"))
	assert.True(t, strings.HasPrefix(header.Get("Subject"), "=?utf-8?"), "subject must be MIME-encoded: %q", header.Get("Subject"))
	assert.NotContains(t, header.Get("Subject"), "ñ")
	assert.Equal(t, "Informe ñ", subject)
	assert.Equal(t, "Hola\nmundo ñ", body)
}

func TestMailCreateDraftStoresWithoutSending(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, `{"id":"d1","message":{"id":"m1"}}`)
	})
	id, err := google.NewMail(srv.Client(), srv.URL).CreateDraft(context.Background(), outgoing(t))
	require.NoError(t, err)
	assert.Equal(t, "d1", id)

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].Method)
	assert.Equal(t, "/gmail/v1/users/me/drafts", reqs[0].Path)
	assert.Equal(t, "application/json", reqs[0].CType)
	assertBuiltMessage(t, rawField(t, reqs[0].Body))
}

func TestMailSendPostsRawMessage(t *testing.T) {
	srv, rec := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, `{"id":"m9"}`)
	})
	require.NoError(t, google.NewMail(srv.Client(), srv.URL).Send(context.Background(), outgoing(t)))

	reqs := rec.all()
	require.Len(t, reqs, 1)
	assert.Equal(t, http.MethodPost, reqs[0].Method)
	assert.Equal(t, "/gmail/v1/users/me/messages/send", reqs[0].Path)
	assertBuiltMessage(t, rawField(t, reqs[0].Body))
}

func TestMailWriteErrorsMapToDomain(t *testing.T) {
	const secret = "token-SECRETO-123"
	insufficient := `{"error":{"code":403,"message":"` + secret + `","errors":[{"reason":"insufficientPermissions"}]}}`
	rate := `{"error":{"code":403,"message":"` + secret + `","errors":[{"reason":"userRateLimitExceeded"}]}}`
	cases := []struct {
		name   string
		status int
		body   string
		call   func(ctx context.Context, m outbound.Mail) error
		want   error
	}{
		{"read 401", http.StatusUnauthorized, secret, readCall, cerrors.ErrUnauthorized},
		{"read 403 without permission", http.StatusForbidden, insufficient, readCall, cerrors.ErrUnauthorized},
		{"read 403 rate limit", http.StatusForbidden, rate, readCall, cerrors.ErrProvider},
		{"read 404", http.StatusNotFound, secret, readCall, cerrors.ErrNotFound},
		{"read 500", http.StatusInternalServerError, secret, readCall, cerrors.ErrProvider},
		{"draft 403 without permission", http.StatusForbidden, insufficient, draftCall, cerrors.ErrUnauthorized},
		{"send 429", http.StatusTooManyRequests, rate, sendCall, cerrors.ErrProvider},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Leak", secret)
				reply(w, c.status, c.body)
			})
			err := c.call(context.Background(), google.NewMail(srv.Client(), srv.URL))
			assert.ErrorIs(t, err, c.want)
			assert.NotContains(t, err.Error(), secret)
		})
	}
}

func readCall(ctx context.Context, m outbound.Mail) error {
	_, err := m.Read(ctx, "m1")
	return err
}

func draftCall(ctx context.Context, m outbound.Mail) error {
	_, err := m.CreateDraft(ctx, outgoingFixture())
	return err
}

func sendCall(ctx context.Context, m outbound.Mail) error {
	return m.Send(ctx, outgoingFixture())
}

func outgoingFixture() models.OutgoingMail {
	message, _ := models.NewOutgoingMail([]string{"bob@example.com"}, nil, nil, "hola", "cuerpo")
	return message
}

func TestMailDefaultBaseURL(t *testing.T) {
	tr := &fakeTransport{}
	_, err := google.NewMail(&http.Client{Transport: tr}, "").Search(context.Background(), "", 1)
	require.NoError(t, err)
	require.NotNil(t, tr.got)
	assert.Equal(t, "https", tr.got.Scheme)
	assert.Equal(t, "gmail.googleapis.com", tr.got.Host)
	assert.Equal(t, gmailList, tr.got.Path)
}
