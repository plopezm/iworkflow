package google_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
)

const sendSecret = "SECRETO-ENVIO-456"

// dropConnection closes the connection after the request was read, so no reply comes back.
func dropConnection(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	_ = conn.Close()
}

// truncatedReply answers 200 with a body that promises more bytes than it sends.
func truncatedReply(w http.ResponseWriter, _ *http.Request) {
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"id\":")
	_ = buf.Flush()
}

// stallAfterRead holds the reply until the client gives up.
func stallAfterRead(_ http.ResponseWriter, r *http.Request) {
	<-r.Context().Done()
}

func TestMailSendIsUnknownWhenTheReplyIsLost(t *testing.T) {
	srv, _ := newServer(t, dropConnection)

	err := google.NewMail(srv.Client(), srv.URL).Send(context.Background(), outgoingFixture())

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
}

func TestMailSendIsUnknownOnAGatewayStatus(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Leak", sendSecret)
				reply(w, status, `{"error":{"message":"`+sendSecret+`"}}`)
			})

			err := google.NewMail(srv.Client(), srv.URL).Send(context.Background(), outgoingFixture())

			assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.ErrorContains(t, err, "do not retry before checking the sent folder")
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestMailSendIsUnknownWhenTheDeadlineStopsAWrittenRequest(t *testing.T) {
	srv, _ := newServer(t, stallAfterRead)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := google.NewMail(srv.Client(), srv.URL).Send(ctx, outgoingFixture())

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, context.DeadlineExceeded, "the cause stays reachable for the caller")
}

func TestMailSendIsSuccessWhateverAnAcceptedReplyHolds(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"body cannot be read": truncatedReply,
		"body over the limit": func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, strings.Repeat("a", 9<<20)) },
		"body is not JSON":    func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, "<html>") },
	}
	for name, handle := range cases {
		t.Run(name, func(t *testing.T) {
			srv, _ := newServer(t, handle)

			require.NoError(t, google.NewMail(srv.Client(), srv.URL).Send(context.Background(), outgoingFixture()))
		})
	}
}

func TestMailSendIsDefiniteWhenTheProviderRejectsIt(t *testing.T) {
	insufficient := `{"error":{"errors":[{"reason":"insufficientPermissions"}]}}`
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"bad request", http.StatusBadRequest, `{"error":{"message":"` + sendSecret + `"}}`, cerrors.ErrProvider},
		{"unauthorized", http.StatusUnauthorized, sendSecret, cerrors.ErrUnauthorized},
		{"forbidden without permission", http.StatusForbidden, insufficient, cerrors.ErrUnauthorized},
		{"not found", http.StatusNotFound, sendSecret, cerrors.ErrNotFound},
		{"too many requests", http.StatusTooManyRequests, `{"error":{"errors":[{"reason":"rateLimitExceeded"}]}}`, cerrors.ErrProvider},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
				reply(w, c.status, c.body)
			})

			err := google.NewMail(srv.Client(), srv.URL).Send(context.Background(), outgoingFixture())

			assert.ErrorIs(t, err, c.want)
			assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestMailSendIsDefiniteWhenTheRequestNeverReachesTheProvider(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	refused := "http://" + listener.Addr().String()
	require.NoError(t, listener.Close())

	err = google.NewMail(&http.Client{}, refused).Send(context.Background(), outgoingFixture())
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a refused connection sent nothing")

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(tlsSrv.Close)
	// The default roots do not trust the test certificate, so the handshake fails before any request is written.
	err = google.NewMail(&http.Client{}, tlsSrv.URL).Send(context.Background(), outgoingFixture())
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a failed TLS handshake sent nothing")
}

func TestMailReadAndSearchKeepTheirErrorsOutsideSends(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusServiceUnavailable, "x") })
	_, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)

	truncated, _ := newServer(t, truncatedReply)
	_, err = google.NewMail(truncated.Client(), truncated.URL).Read(context.Background(), "m1")
	assert.ErrorIs(t, err, cerrors.ErrProvider, "a read still needs its body")
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
}
