package inbound_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/application"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
)

// Spec no-default-agent S2: the mode prompt comes after the agent. While the agent question is open it waits (the slot
// stays, and the dialog is not shown); once the agent is chosen or nothing is installed, it is asked.

// modeStore reports whether a mode was stored; the rest of the repository is never called here.
type modeStore struct {
	outbound.PreferencesRepository
	chosen    bool
	chosenErr error
}

func (s modeStore) DefaultAgentModeChosen(context.Context) (bool, error) {
	return s.chosen, s.chosenErr
}

// fixedGate answers the agent question with a fixed value.
type fixedGate struct {
	settled bool
	err     error
}

func (g fixedGate) AgentQuestionSettled(context.Context) (bool, error) {
	return g.settled, g.err
}

func newModePromptRouter(store modeStore, gate inbound.AgentChoiceGate) http.Handler {
	handlers := inbound.NewHandlers(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, inbound.UseCases{
		IsDefaultAgentModeChosen: application.NewIsDefaultAgentModeChosen(store),
		AgentChoice:              gate,
	})
	router := chi.NewRouter()
	handlers.Routes(router)
	return web.Locale(router)
}

// getModePrompt asks for the prompt the way the page does: with the language cookie when one was chosen.
func getModePrompt(router http.Handler, lang string) string {
	req := httptest.NewRequest(http.MethodGet, "/preferences/agent-mode/prompt", nil)
	if lang != "" {
		req.Header.Set("Cookie", "iw-lang="+lang)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Body.String()
}

func TestModePromptOrderFollowsTheAgentQuestion(t *testing.T) {
	const waiting = `hx-trigger="agent-chosen from:body"`
	tests := []struct {
		name  string
		lang  string
		store modeStore
		gate  inbound.AgentChoiceGate
		// wantDialog and wantWaiting describe the answer: the dialog, the waiting slot, or neither (an empty body).
		wantDialog  bool
		wantWaiting bool
	}{
		{name: "language not chosen: nothing, whatever the agent", gate: fixedGate{settled: false}},
		{name: "mode already chosen: nothing", lang: "es", store: modeStore{chosen: true}, gate: fixedGate{settled: false}},
		{name: "agent question open: the slot waits", lang: "es", gate: fixedGate{settled: false}, wantWaiting: true},
		{name: "agent chosen or none installed: the dialog", lang: "es", gate: fixedGate{settled: true}, wantDialog: true},
		{name: "the agent read fails: the slot waits, it does not ask", lang: "es", gate: fixedGate{err: errors.New("locked")}, wantWaiting: true},
		{name: "no agent question wired: the dialog as before", lang: "es", gate: nil, wantDialog: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body := getModePrompt(newModePromptRouter(tc.store, tc.gate), tc.lang)

			require.Equal(t, tc.wantDialog, strings.Contains(body, `id="agent-mode-prompt"`), "dialog: %q", body)
			require.Equal(t, tc.wantWaiting, strings.Contains(body, waiting), "waiting slot: %q", body)
			if !tc.wantDialog && !tc.wantWaiting {
				require.Empty(t, body)
			}
		})
	}
}
