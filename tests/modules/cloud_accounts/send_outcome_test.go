package cloud_accounts_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/ews"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
)

const sendLeak = "SECRETO-CRUCE-345"

// sendAdapter is one provider adapter of the Mail port, built over a TLS endpoint.
type sendAdapter struct {
	name string
	mail func(srv *httptest.Server) outbound.Mail
}

// sendAdapters are the three mail adapters, each reached only through the outbound.Mail port.
var sendAdapters = []sendAdapter{
	{name: "google", mail: func(srv *httptest.Server) outbound.Mail { return google.NewMail(srv.Client(), srv.URL) }},
	{name: "msgraph", mail: func(srv *httptest.Server) outbound.Mail { return msgraph.NewMail(srv.Client(), srv.URL+"/v1.0") }},
	{name: "ews", mail: func(srv *httptest.Server) outbound.Mail {
		return ews.NewMail(srv.Client(), srv.URL+"/EWS/Exchange.asmx")
	}},
}

// sendScenario is one way the provider answers a send. expect gives, per adapter, the error Send must return; nil means accepted.
type sendScenario struct {
	name    string
	handle  http.HandlerFunc
	refused bool
	expect  map[string]error
}

func allAdapters(err error) map[string]error {
	out := map[string]error{}
	for _, a := range sendAdapters {
		out[a.name] = err
	}
	return out
}

// reply writes a status and a body that carries a secret, which no error may show.
func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Leak", sendLeak)
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body+sendLeak)
	}
}

// dropAfterRequest reads the request and closes the connection without a reply.
func dropAfterRequest(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	_ = conn.Close()
}

// cutAfterRequest reads the request and answers 200 with a body that is cut before its end.
func cutAfterRequest(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/xml\r\nContent-Length: 500\r\n\r\n<s:Envelope")
	_ = buf.Flush()
}

var sendScenarios = []sendScenario{
	{
		name:   "reply lost after the request was sent",
		handle: dropAfterRequest,
		expect: allAdapters(cerrors.ErrSendOutcomeUnknown),
	},
	{
		name:   "gateway unavailable",
		handle: reply(http.StatusServiceUnavailable, "down"),
		expect: allAdapters(cerrors.ErrSendOutcomeUnknown),
	},
	{
		name:   "provider rejects the message",
		handle: reply(http.StatusBadRequest, "bad"),
		expect: allAdapters(cerrors.ErrProvider),
	},
	{
		name:   "provider refuses the credential",
		handle: reply(http.StatusUnauthorized, "no"),
		expect: allAdapters(cerrors.ErrUnauthorized),
	},
	{
		name:    "connection refused before anything was sent",
		refused: true,
		expect:  allAdapters(cerrors.ErrProvider),
	},
	{
		name:   "accepted with a body that cannot be read",
		handle: cutAfterRequest,
		expect: map[string]error{"google": nil, "msgraph": nil, "ews": cerrors.ErrSendOutcomeUnknown},
	},
}

func TestSendOutcomeIsTheSameThroughEveryMailAdapter(t *testing.T) {
	for _, adapter := range sendAdapters {
		for _, scenario := range sendScenarios {
			t.Run(adapter.name+"/"+scenario.name, func(t *testing.T) {
				var mail outbound.Mail
				if scenario.refused {
					mail = adapter.mail(closedEndpoint(t))
				} else {
					srv := httptest.NewTLSServer(scenario.handle)
					t.Cleanup(srv.Close)
					mail = adapter.mail(srv)
				}

				err := mail.Send(context.Background(), sendMessage(t))

				want := scenario.expect[adapter.name]
				if want == nil {
					require.NoError(t, err)
					return
				}
				require.Error(t, err)
				assert.ErrorIs(t, err, want)
				assert.NotContains(t, err.Error(), sendLeak, "an error never carries a body, a header or a secret")
				if errors.Is(want, cerrors.ErrSendOutcomeUnknown) {
					assert.ErrorContains(t, err, "do not retry before checking the sent folder")
				} else {
					assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown, "a definite failure must not ask the user to check the sent folder")
				}
			})
		}
	}
}

// closedEndpoint is a TLS endpoint that refuses every connection: nothing listens on its port anymore.
func closedEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	return srv
}

// A token refresh that is refused still goes over the network, on the context of the send. That write is not the message,
// so the send reports the refusal, not an unknown outcome, and nothing reaches the mail host.
func TestASendWhoseTokenRefreshIsRefusedIsNotAnUnknownOutcome(t *testing.T) {
	var graphHits atomic.Int32
	graph := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { graphHits.Add(1) }))
	t.Cleanup(graph.Close)
	tokenEndpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(tokenEndpoint.Close)
	fixture := newBearerFixture(t, graph, func(ctx context.Context, _ models.Account, _ string, _ string) (models.TokenSet, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint.URL, strings.NewReader("grant_type=refresh_token"))
		if err != nil {
			return models.TokenSet{}, err
		}
		resp, err := tokenEndpoint.Client().Do(req)
		if err != nil {
			return models.TokenSet{}, err
		}
		_ = resp.Body.Close()
		return models.TokenSet{}, cerrors.ErrUnauthorized
	})
	ctx := context.Background()
	require.NoError(t, fixture.tokens.Save(ctx, fixture.account.ID(), models.TokenSet{
		AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresAt: bearerNow.Add(-time.Minute),
	}))
	client, err := fixture.authorizer.Client(ctx, fixture.account.ID())
	require.NoError(t, err)

	err = msgraph.NewMail(client, graph.URL+"/v1.0").Send(ctx, sendMessage(t))

	assert.ErrorIs(t, err, cerrors.ErrUnauthorized)
	assert.NotErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.Zero(t, graphHits.Load(), "no message reached the mail host")
}

func sendMessage(t *testing.T) models.OutgoingMail {
	t.Helper()
	message, err := models.NewOutgoingMail([]string{"ana@example.com"}, nil, nil, "Hola", "cuerpo")
	require.NoError(t, err)
	return message
}
