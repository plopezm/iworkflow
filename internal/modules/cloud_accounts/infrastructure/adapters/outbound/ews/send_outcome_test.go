package ews

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

const sendSecret = "SECRETO-ENVIO-012"

// sendServer starts an HTTPS endpoint whose handler is h. The request body is read first, so the handler can cut the reply.
func sendServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// dropConnection closes the connection without any reply.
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
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/xml\r\nContent-Length: 500\r\n\r\n<s:Envelope")
	_ = buf.Flush()
}

// stallAfterRead holds the reply until the client gives up.
func stallAfterRead(_ http.ResponseWriter, r *http.Request) {
	<-r.Context().Done()
}

func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func createdOK() string {
	return envelope(`<m:CreateItemResponse><m:ResponseMessages><m:CreateItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode></m:CreateItemResponseMessage></m:ResponseMessages></m:CreateItemResponse>`)
}

func TestSendIsUnknownWhenTheReplyIsLost(t *testing.T) {
	srv := sendServer(t, dropConnection)

	err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
}

func TestSendIsUnknownWhenTheReplyIsNotAUsableSOAPAnswer(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"200 with garbage":         func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, "not xml") },
		"200 with an empty body":   func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, "") },
		"200 without the result":   func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, envelope("")) },
		"200 cut before the end":   truncatedReply,
		"200 over the reply limit": func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, strings.Repeat("a", 9<<20)) },
		"500 that is not SOAP": func(w http.ResponseWriter, _ *http.Request) {
			reply(w, http.StatusInternalServerError, "<html>"+sendSecret)
		},
		"502 gateway":         func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusBadGateway, sendSecret) },
		"503 unavailable":     func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusServiceUnavailable, sendSecret) },
		"504 gateway timeout": func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusGatewayTimeout, sendSecret) },
	}
	for name, handle := range cases {
		t.Run(name, func(t *testing.T) {
			srv := sendServer(t, handle)

			err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))

			assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.ErrorContains(t, err, "do not retry before checking the sent folder")
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestSendIsUnknownWhenTheDeadlineStopsAWrittenRequest(t *testing.T) {
	srv := sendServer(t, stallAfterRead)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Send(ctx, outgoing(t))

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, context.DeadlineExceeded, "the cause stays reachable for the caller")
}

func TestSendIsDefiniteWhenExchangeRejectsIt(t *testing.T) {
	fault := envelope(`<s:Fault><faultcode>s:Server</faultcode><faultstring>` + sendSecret + `</faultstring></s:Fault>`)
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"SOAP fault on 500", http.StatusInternalServerError, fault, cerrors.ErrProvider},
		{"error response code on 200", http.StatusOK, errorResponse("CreateItem", "ErrorInvalidRecipients"), cerrors.ErrProvider},
		{"bad request", http.StatusBadRequest, sendSecret, cerrors.ErrProvider},
		{"unauthorized", http.StatusUnauthorized, sendSecret, cerrors.ErrUnauthorized},
		{"forbidden", http.StatusForbidden, sendSecret, cerrors.ErrUnauthorized},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := sendServer(t, func(w http.ResponseWriter, _ *http.Request) { reply(w, c.status, c.body) })

			err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))

			assert.ErrorIs(t, err, c.want)
			assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
			assert.NotContains(t, err.Error(), sendSecret)
		})
	}
}

func TestSendIsDefiniteWhenTheRequestNeverReachesTheServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	refused := "https://" + listener.Addr().String() + "/EWS/Exchange.asmx"
	require.NoError(t, listener.Close())

	err = NewMail(&http.Client{}, refused).Send(context.Background(), outgoing(t))
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a refused connection sent nothing")

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(tlsSrv.Close)
	// The default roots do not trust the test certificate, so the handshake fails before any request is written.
	err = NewMail(&http.Client{}, tlsSrv.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a failed TLS handshake sent nothing")
}

func TestSearchKeepsItsErrorsOutsideSends(t *testing.T) {
	srv := sendServer(t, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, "not xml") })
	_, err := NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a search does not send anything")

	unavailable := sendServer(t, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusServiceUnavailable, "x") })
	_, err = NewMail(unavailable.Client(), unavailable.URL+"/EWS/Exchange.asmx").Search(context.Background(), "", 1)
	assert.ErrorIs(t, err, cerrors.ErrProvider)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
}

// A redirect the client refuses (to another host, or one that never ends) left the request unprocessed, so the send is a
// definite failure, not an unknown outcome.
func TestSendToARedirectingEndpointIsDefiniteFailure(t *testing.T) {
	var reached atomic.Int32
	target := sendServer(t, func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		reply(w, http.StatusOK, createdOK())
	})
	t.Run("to another host", func(t *testing.T) {
		elsewhere := sendServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/EWS/Exchange.asmx", http.StatusFound)
		})

		err := NewMail(elsewhere.Client(), elsewhere.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))

		assert.ErrorIs(t, err, cerrors.ErrProvider)
		assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
		assert.Zero(t, reached.Load(), "the other host must receive no message")
	})
	t.Run("in a loop", func(t *testing.T) {
		loop := sendServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://"+r.Host+r.URL.Path, http.StatusTemporaryRedirect)
		})

		err := NewMail(loop.Client(), loop.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t))

		assert.ErrorIs(t, err, cerrors.ErrProvider)
		assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	})
}

func TestSendSucceedsOnAnAcceptedReply(t *testing.T) {
	srv := sendServer(t, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, createdOK()) })

	require.NoError(t, NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx").Send(context.Background(), outgoing(t)))
}
