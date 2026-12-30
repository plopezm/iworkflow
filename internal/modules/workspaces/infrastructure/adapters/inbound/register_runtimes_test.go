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

// A chosen agent the probes did not list (inconclusive, slow Windows, or gone) stays a selected option, so the submit
// sends it and the save reports it, instead of registering the workspace with the system agent.
func TestRegisterRuntimesKeepsAChosenAgentTheListLacks(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.RegisterRuntimes([]state.AgentsOption{{Value: "pi", Label: "pi"}}, "codex"))

	body := rec.Body.String()
	assert.Regexp(t, `value="codex"[^>]*selected`, body, "the chosen agent is kept and selected")
	assert.Regexp(t, `value="pi"`, body, "the installed agents are still offered")
	assert.Equal(t, 1, strings.Count(body, `value="codex"`), "the chosen agent is offered once")
}

func TestRegisterRuntimesKeepsTheChosenAgentWhenNoAgentIsListed(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.RegisterRuntimes(nil, "codex"))

	body := rec.Body.String()
	assert.Contains(t, body, `name="default_runtime"`, "a choice with an empty list still renders the selector")
	assert.Regexp(t, `value="codex"[^>]*selected`, body)
}

func TestRegisterRuntimesDoesNotDuplicateAListedChosenAgent(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.RegisterRuntimes([]state.AgentsOption{{Value: "pi", Label: "pi"}, {Value: "codex", Label: "codex"}}, "codex"))

	body := rec.Body.String()
	assert.Equal(t, 1, strings.Count(body, `value="codex"`))
	assert.Regexp(t, `value="codex"[^>]*selected`, body)
}

func TestLazyRuntimesEndpointKeepsAChosenAgentTheProbesDidNotList(t *testing.T) {
	router := chi.NewRouter()
	NewHandlers(UseCases{ListAgentRuntimes: application.NewListAgentRuntimes(fakeRegisterRuntimes{})}).Mount(router)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workspaces/register/runtimes?default_runtime=codex", nil))

	assert.Regexp(t, `value="codex"[^>]*selected`, rec.Body.String(), "the lazy selector sends the choice even with no agents listed")
}

func TestRejectedRegisterKeepsAChosenAgentTheListLacks(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFragments(rec, httptest.NewRequest(http.MethodGet, "/", nil), components.WorkspaceRegister(state.RegisterForm{
		Name:           "Demo",
		Runtimes:       []state.AgentsOption{{Value: "pi", Label: "pi"}},
		DefaultRuntime: "codex",
		Error:          "el agente elegido para el workspace no existe: codex",
	}))

	body := rec.Body.String()
	assert.Regexp(t, `value="codex"[^>]*selected`, body, "the rejected form still sends the chosen agent")
	assert.Contains(t, body, "el agente elegido para el workspace no existe: codex", "the error is visible")
}
