package msgraph_test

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
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
)

const sendSecret = "SECRETO-ENVIO-789"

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

func sendMessage(t *testing.T) (string, []string) {
	t.Helper()
	return "Hola", []string{"ana@example.com"}
}

func TestMailSendIsUnknownWhenTheReplyIsLost(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, dropConnection)
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")

	err := msgraph.NewMail(client, srv.URL+"/v1.0").Send(context.Background(), msg)

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
}

func TestMailSendIsUnknownOnAGatewayStatus(t *testing.T) {
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Secret", sendSecret)
				writeJSON(w, status, `{"error":{"message":"`+sendSecret+`"}}`)
			})

			err := msgraph.NewMail(client, srv.URL+"/v1.0").Send(context.Background(), msg)

			assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.ErrorContains(t, err, "do not retry before checking the sent folder")
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestMailSendIsUnknownWhenTheDeadlineStopsAWrittenRequest(t *testing.T) {
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")
	srv, client := newGraph(t, &recorder{}, stallAfterRead)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := msgraph.NewMail(client, srv.URL+"/v1.0").Send(ctx, msg)

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, context.DeadlineExceeded, "the cause stays reachable for the caller")
}

func TestMailSendIsSuccessWhateverAnAcceptedReplyHolds(t *testing.T) {
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")
	cases := map[string]http.HandlerFunc{
		"body cannot be read": truncatedReply,
		"body over the limit": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusAccepted, strings.Repeat("a", 9<<20))
		},
		"body is not JSON": func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusAccepted, "<html>") },
	}
	for name, handle := range cases {
		t.Run(name, func(t *testing.T) {
			srv, client := newGraph(t, &recorder{}, handle)

			require.NoError(t, msgraph.NewMail(client, srv.URL+"/v1.0").Send(context.Background(), msg))
		})
	}
}

func TestMailSendIsDefiniteWhenTheProviderRejectsIt(t *testing.T) {
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"bad request", http.StatusBadRequest, cerrors.ErrProvider},
		{"unauthorized", http.StatusUnauthorized, cerrors.ErrUnauthorized},
		{"forbidden", http.StatusForbidden, cerrors.ErrUnauthorized},
		{"not found", http.StatusNotFound, cerrors.ErrNotFound},
		{"too many requests", http.StatusTooManyRequests, cerrors.ErrProvider},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, c.status, `{"error":{"message":"`+sendSecret+`"}}`)
			})

			err := msgraph.NewMail(client, srv.URL+"/v1.0").Send(context.Background(), msg)

			assert.ErrorIs(t, err, c.want)
			assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestMailSendIsDefiniteWhenTheRequestNeverReachesTheProvider(t *testing.T) {
	subject, to := sendMessage(t)
	msg := newOutgoing(t, to, nil, nil, subject, "cuerpo")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	refused := "https://" + listener.Addr().String() + "/v1.0"
	require.NoError(t, listener.Close())

	err = msgraph.NewMail(&http.Client{}, refused).Send(context.Background(), msg)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a refused connection sent nothing")

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(tlsSrv.Close)
	// The default roots do not trust the test certificate, so the handshake fails before any request is written.
	err = msgraph.NewMail(&http.Client{}, tlsSrv.URL+"/v1.0").Send(context.Background(), msg)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a failed TLS handshake sent nothing")
}

func TestMailSearchKeepsItsErrorsOutsideSends(t *testing.T) {
	srv, client := newGraph(t, &recorder{}, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusServiceUnavailable, "x")
	})
	_, err := msgraph.NewMail(client, srv.URL+"/v1.0").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)

	truncated, truncatedClient := newGraph(t, &recorder{}, truncatedReply)
	_, err = msgraph.NewMail(truncatedClient, truncated.URL+"/v1.0").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider, "a search still needs its body")
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
}
