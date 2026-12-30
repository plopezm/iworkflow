package inbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/workspaces/application"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/workspaces/presentation/components"
	"iworkflow/internal/modules/workspaces/presentation/state"
)

type unprobedRuntimes struct{ countingRuntimes }

func (*unprobedRuntimes) Ready(context.Context) bool { return false }

func TestFormWithUnknownRuntimesDoesNotWaitAndAsksForThemLater(t *testing.T) {
	runtimes := &unprobedRuntimes{}
	handlers := NewHandlers(UseCases{
		ListAgentRuntimes: application.NewListAgentRuntimes(runtimes),
		ListAgentsFiles:   application.NewListAgentsFileOptions(&countingAgents{}),
	})

	form := handlers.registerForm(context.Background(), dto.RegisterWorkspaceDTO{})
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.WorkspaceRegister(form))

	assert.Zero(t, runtimes.calls.Load())
	assert.Contains(t, rec.Body.String(), `hx-get="/workspaces/register/runtimes?default_runtime="`)
	assert.Contains(t, rec.Body.String(), `hx-trigger="load"`)
	// The stand-in has no triggers of its own, so the agent selector it is replaced with morphs into it (AGENTS.md).
	assert.Regexp(t, `id="workspace-register-runtimes"[^>]*hx-swap="morph:outerHTML"`, rec.Body.String())
}

func TestTheLazyAgentSelectorKeepsTheChosenAgentUntilTheProbesAnswer(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.WorkspaceRegister(state.RegisterForm{
		RuntimesPending: true,
		DefaultRuntime:  "pi",
	}))

	assert.Regexp(t, `<input type="hidden" name="default_runtime" value="pi"`, rec.Body.String(), "a submit before the selector arrives still sends the choice")
}

func TestRegisterRuntimesWithoutAgentsAnswersNothing(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.RegisterRuntimes(nil, ""))

	assert.Empty(t, strings.TrimSpace(rec.Body.String()), "an empty answer leaves the stand-in with nothing to morph into")
}

func TestRegisterRuntimesAnswersTheSelectorKeepingTheChoice(t *testing.T) {
	router := chi.NewRouter()
	NewHandlers(UseCases{ListAgentRuntimes: application.NewListAgentRuntimes(listedRuntimes{})}).Mount(router)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workspaces/register/runtimes?default_runtime=pi", nil))

	assert.Contains(t, rec.Body.String(), `name="default_runtime"`)
	assert.Regexp(t, `value="pi"[^>]*selected`, rec.Body.String())
}
