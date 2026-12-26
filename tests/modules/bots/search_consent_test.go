package bots_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
)

// gateAnswer is what the earlier first-run questions answer to the dialog: settled, not yet, or a failed read.
type gateAnswer struct {
	settled bool
	err     error
}

func (g gateAnswer) EarlierQuestionsSettled(context.Context) (bool, error) {
	return g.settled, g.err
}

// searchConsentRouter serves the first-run dialog and the web search tab over the fixture's database, with the given gate
// and managed instance. The language cookie is read as the page reads it.
func searchConsentRouter(t *testing.T, env screenEnv, gate inbound.FirstRunGate, instance outbound.LocalSearchState) http.Handler {
	t.Helper()
	handlers := inbound.NewHandlers(inbound.UseCases{
		LocalSearch:         instance,
		SetLocalSearch:      application.NewSetLocalSearch(env.consent, nil),
		GetSearchConsent:    application.NewGetLocalSearchConsent(env.consent),
		ChooseSearchConsent: application.NewChooseLocalSearch(env.consent),
		GetWebSearch:        application.NewGetWebSearch(env.web),
		FirstRunGate:        gate,
		Logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	router := chi.NewRouter()
	handlers.Mount(router)
	return web.Locale(router)
}

// send makes one request the way the page does: a form body, and the language cookie when one was chosen.
func send(router http.Handler, method string, path string, lang string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if lang != "" {
		req.Header.Set("Cookie", "iw-lang="+lang)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// The dialog is asked only when it can be answered: the language is chosen, the managed instance is not turned off, nobody
// has answered, no provider is saved and the earlier questions are settled. Otherwise the answer is empty (nothing to show) or
// the waiting slot (an earlier question is still open).
func TestSearchConsentDialogIsAskedOnlyWhenItCanBeAnswered(t *testing.T) {
	running := &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}}
	disabled := &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchDisabled}}
	cases := map[string]struct {
		lang     string
		instance outbound.LocalSearchState
		answer   *bool
		provider bool
		gate     inbound.FirstRunGate
		want     string
	}{
		"language not chosen":         {lang: "", instance: running, gate: gateAnswer{settled: true}, want: "empty"},
		"turned off by IWF_SEARXNG":   {lang: "es", instance: disabled, gate: gateAnswer{settled: true}, want: "empty"},
		"answered yes":                {lang: "es", instance: running, answer: boolPtr(true), gate: gateAnswer{settled: true}, want: "empty"},
		"answered no":                 {lang: "es", instance: running, answer: boolPtr(false), gate: gateAnswer{settled: true}, want: "empty"},
		"provider saved":              {lang: "es", instance: running, provider: true, gate: gateAnswer{settled: true}, want: "empty"},
		"earlier question open":       {lang: "es", instance: running, gate: gateAnswer{settled: false}, want: "waiting"},
		"earlier question unreadable": {lang: "es", instance: running, gate: gateAnswer{err: errors.New("locked")}, want: "waiting"},
		"asked":                       {lang: "es", instance: running, gate: gateAnswer{settled: true}, want: "dialog"},
		"asked without a gate":        {lang: "en", instance: running, gate: nil, want: "dialog"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := newScreenEnv(t, nil)
			ctx := context.Background()
			if tc.answer != nil {
				require.NoError(t, env.consent.SaveSearchConsent(ctx, *tc.answer))
			}
			if tc.provider {
				require.NoError(t, env.web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "searxng", BaseURL: "http://127.0.0.1:9"}))
			}
			router := searchConsentRouter(t, env, tc.gate, tc.instance)

			body := send(router, http.MethodGet, "/bots/search-consent/prompt", tc.lang, nil).Body.String()

			switch tc.want {
			case "empty":
				assert.Empty(t, body)
			case "waiting":
				assert.Contains(t, body, `hx-trigger="iw:first-run-answered from:body, agent-chosen from:body"`)
				assert.NotContains(t, body, `role="dialog"`)
			case "dialog":
				assert.Contains(t, body, `id="bots-search-consent"`)
				assert.Contains(t, body, `hx-post="/bots/search-consent"`)
			}
		})
	}
}

func boolPtr(v bool) *bool { return &v }

// An answer is stored once: Install and Not now both persist, and a second answer (another tab, a late click) keeps the first.
// The dialog's answer removes it with an empty body; an invalid answer is refused and stores nothing.
func TestSearchConsentAnswerIsStoredOnce(t *testing.T) {
	ctx := context.Background()
	env := newScreenEnv(t, nil)
	router := searchConsentRouter(t, env, nil, &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}})

	rec := send(router, http.MethodPost, "/bots/search-consent", "es", url.Values{"enabled": {"1"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Body.String(), "the answer removes the dialog")
	enabled, answered, err := env.consent.GetSearchConsent(ctx)
	require.NoError(t, err)
	assert.True(t, answered)
	assert.True(t, enabled)

	rec = send(router, http.MethodPost, "/bots/search-consent", "es", url.Values{"enabled": {"0"}})
	require.Equal(t, http.StatusOK, rec.Code)
	enabled, _, err = env.consent.GetSearchConsent(ctx)
	require.NoError(t, err)
	assert.True(t, enabled, "the answer stored first is kept")

	rec = send(router, http.MethodPost, "/bots/search-consent", "es", url.Values{"enabled": {"maybe"}})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestSearchConsentNotNowIsStoredAsNo(t *testing.T) {
	ctx := context.Background()
	env := newScreenEnv(t, nil)
	router := searchConsentRouter(t, env, nil, &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}})

	rec := send(router, http.MethodPost, "/bots/search-consent", "en", url.Values{"enabled": {"0"}})
	require.Equal(t, http.StatusOK, rec.Code)
	enabled, answered, err := env.consent.GetSearchConsent(ctx)
	require.NoError(t, err)
	assert.True(t, answered, "declining is an answer: the dialog is not asked again")
	assert.False(t, enabled)

	// Asked again later, a declined answer shows nothing.
	body := send(router, http.MethodGet, "/bots/search-consent/prompt", "en", nil).Body.String()
	assert.Empty(t, body)
}

// The web search tab turns the managed instance on and off at any time, and answers with the whole screen.
func TestWebSearchTabTurnsTheLocalSearchOnAndOff(t *testing.T) {
	ctx := context.Background()
	env := newScreenEnv(t, nil)
	router := searchConsentRouter(t, env, nil, &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchNotEnabled}})

	rec := send(router, http.MethodPost, "/bots/web/local/enable", "en", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Local search turned on.")
	assert.Contains(t, rec.Body.String(), `morph:outerHTML`)
	// The fixture's instance still reports not enabled: the toggle follows the stored answer, so it flips at once.
	assert.Contains(t, rec.Body.String(), "Turn off the local search")
	enabled, answered, err := env.consent.GetSearchConsent(ctx)
	require.NoError(t, err)
	assert.True(t, answered)
	assert.True(t, enabled)

	rec = send(router, http.MethodPost, "/bots/web/local/disable", "en", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Local search turned off.")
	enabled, _, err = env.consent.GetSearchConsent(ctx)
	require.NoError(t, err)
	assert.False(t, enabled, "turning it off replaces the answer, unlike the first-run dialog")
}

// The status endpoint of the tab answers the phase the supervisor reports, here not_enabled.
func TestWebSearchTabShowsTheNotEnabledPhase(t *testing.T) {
	env := newScreenEnv(t, nil)
	router := searchConsentRouter(t, env, nil, &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchNotEnabled}})

	rec := send(router, http.MethodGet, "/bots/web/status", "en", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-web-phase="not_enabled"`)
}
