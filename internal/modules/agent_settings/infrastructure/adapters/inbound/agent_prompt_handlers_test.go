package inbound_test

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound"
)

// Spec no-default-agent S2: the first-run agent prompt is asked after the language, offers the installed agents and
// stores the first choice only.

// promptStore is what the prompt reads and writes: the settings row and the first-choice store.
type promptStore interface {
	outbound.AgentSettingsRepositoryPort
	outbound.AgentRuntimeChoicePort
}

// ChooseRuntimeIfUnset stores the runtime only when none is stored, under the lock the other fake calls use.
func (f *fakeRepository) ChooseRuntimeIfUnset(_ context.Context, runtime models.AgentRuntime) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.settings.Runtime != nil {
		return false, nil
	}
	f.settings.Runtime = &runtime
	return true, nil
}

// unreadableStore fails every read and write, as a damaged database does.
type unreadableStore struct{}

func (unreadableStore) Get(context.Context) (models.AgentSettings, error) {
	return models.AgentSettings{}, agenterrors.Repository(errors.New("locked"))
}

func (unreadableStore) Save(context.Context, models.AgentSettings) error { return nil }

func (unreadableStore) ChooseRuntimeIfUnset(context.Context, models.AgentRuntime) (bool, error) {
	return false, agenterrors.Repository(errors.New("locked"))
}

// newPromptRouter mounts the module with the first-run agent prompt wired over store and the installed agents.
func newPromptRouter(t *testing.T, store promptStore, availability outbound.RuntimeAvailabilityPort) http.Handler {
	t.Helper()
	catalogModels := &fakeModels{}
	profiles := &fakeProfiles{catalog: models.ProfileCatalog{Names: []string{"Claude"}}}
	listRuntimes := application.NewListRuntimes(availability)
	handlers := inbound.NewHandlers(
		application.NewGetAgentSettings(store),
		application.NewUpdateAgentSettings(store, catalogModels, profiles),
		application.NewListModels(store, catalogModels),
		application.NewListProfiles(profiles),
		listRuntimes,
	).WithAgentPrompt(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		application.NewIsAgentChosen(store),
		application.NewChooseAgent(store, listRuntimes),
	)
	router := chi.NewRouter()
	handlers.Mount(router)
	return web.Locale(router)
}

// servePrompt sends one request; lang is the language cookie ("" means no language was chosen yet).
func servePrompt(router http.Handler, method, target string, form url.Values, lang string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if lang != "" {
		req.Header.Set("Cookie", "iw-lang="+lang)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestAgentPromptStaysHiddenUntilTheLanguageIsChosen(t *testing.T) {
	router := newPromptRouter(t, &fakeRepository{}, allInstalled{})

	rec := servePrompt(router, http.MethodGet, "/agent-settings/prompt", nil, "")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "the language is asked first")
}

func TestAgentPromptAsksWithOneButtonPerInstalledAgentWhenNoneIsChosen(t *testing.T) {
	router := newPromptRouter(t, &fakeRepository{}, onlyInstalled{models.RuntimePi: true, models.RuntimeClaude: true})

	rec := servePrompt(router, http.MethodGet, "/agent-settings/prompt", nil, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, `id="agent-prompt"`)
	require.Contains(t, body, `role="dialog"`)
	require.Contains(t, body, "¿Qué agente quieres usar?")
	require.Equal(t, 2, strings.Count(body, `<button type="button"`), "one button per installed agent")
	require.Contains(t, body, `hx-post="/agent-settings/prompt"`)
	// The attribute values are HTML-escaped; the assertions compare the values the browser will send.
	visible := html.UnescapeString(body)
	require.Contains(t, visible, `{"runtime":"pi"}`)
	require.Contains(t, visible, `{"runtime":"claude"}`)
	require.NotContains(t, visible, `{"runtime":"cursor"}`, "an agent that is not installed is not offered")
	require.Contains(t, body, `hx-target="#agent-prompt"`)
	require.Contains(t, body, `hx-swap="outerHTML"`)
}

func TestAgentPromptIsEmptyOnceAnAgentIsChosen(t *testing.T) {
	pi := models.RuntimePi
	router := newPromptRouter(t, &fakeRepository{settings: models.AgentSettings{Runtime: &pi}}, allInstalled{})

	rec := servePrompt(router, http.MethodGet, "/agent-settings/prompt", nil, "en")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "a chosen agent is never asked again")
}

func TestAgentPromptIsEmptyWhenNoAgentIsInstalled(t *testing.T) {
	router := newPromptRouter(t, &fakeRepository{}, onlyInstalled{})

	rec := servePrompt(router, http.MethodGet, "/agent-settings/prompt", nil, "en")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "the launch error already explains that there is nothing to pick")
}

func TestAgentPromptIsEmptyWhenTheChosenAgentCannotBeRead(t *testing.T) {
	router := newPromptRouter(t, unreadableStore{}, allInstalled{})

	rec := servePrompt(router, http.MethodGet, "/agent-settings/prompt", nil, "en")

	// Asking again a user who may have chosen could overwrite the choice: a failed read shows nothing.
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())
}

func TestAgentPromptPostStoresTheFirstAgentAndSendsTheChosenEvent(t *testing.T) {
	repository := &fakeRepository{}
	router := newPromptRouter(t, repository, allInstalled{})

	rec := servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"claude"}}, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "an empty body removes the dialog")
	assert.Equal(t, "agent-chosen", rec.Header().Get("HX-Trigger"), "the mode prompt waits for this event")
	stored := repository.snapshot()
	require.NotNil(t, stored.Runtime)
	assert.Equal(t, models.RuntimeClaude, *stored.Runtime)
}

func TestAgentPromptPostKeepsTheOtherSettingsOfTheRow(t *testing.T) {
	high := models.ThinkingHigh
	memory := uint32(2048)
	repository := &fakeRepository{settings: models.AgentSettings{Thinking: &high, MemoryLimitMB: &memory}}
	router := newPromptRouter(t, repository, allInstalled{})

	servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"pi"}}, "es")

	stored := repository.snapshot()
	require.NotNil(t, stored.Runtime)
	assert.Equal(t, models.RuntimePi, *stored.Runtime)
	require.NotNil(t, stored.Thinking, "the thinking level is kept")
	assert.Equal(t, models.ThinkingHigh, *stored.Thinking)
	require.NotNil(t, stored.MemoryLimitMB, "the memory limit is kept")
	assert.Equal(t, uint32(2048), *stored.MemoryLimitMB)
}

func TestAgentPromptPostNeverOverwritesAStoredAgent(t *testing.T) {
	pi := models.RuntimePi
	repository := &fakeRepository{settings: models.AgentSettings{Runtime: &pi}}
	router := newPromptRouter(t, repository, allInstalled{})

	rec := servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"claude"}}, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "a stale dialog just closes")
	assert.Equal(t, "agent-chosen", rec.Header().Get("HX-Trigger"))
	stored := repository.snapshot()
	require.NotNil(t, stored.Runtime)
	assert.Equal(t, models.RuntimePi, *stored.Runtime, "the stored agent is kept")
}

func TestAgentPromptPostRefusesAnUninstalledAgentAndStoresNothing(t *testing.T) {
	repository := &fakeRepository{}
	router := newPromptRouter(t, repository, onlyInstalled{models.RuntimePi: true})

	rec := servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"claude"}}, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, `id="agent-prompt"`, "the dialog stays with the reason")
	require.Contains(t, body, "agente no instalado: claude")
	assert.Empty(t, rec.Header().Get("HX-Trigger"), "no event: the mode prompt keeps waiting")
	assert.Nil(t, repository.snapshot().Runtime)
}

func TestAgentPromptPostRefusesAnUnknownAgentAndStoresNothing(t *testing.T) {
	repository := &fakeRepository{}
	router := newPromptRouter(t, repository, allInstalled{})

	rec := servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"copilot"}}, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "runtime de agente inválido: copilot")
	assert.Nil(t, repository.snapshot().Runtime)
}

func TestAgentPromptPostShowsAStorageFailureInTheDialog(t *testing.T) {
	router := newPromptRouter(t, unreadableStore{}, allInstalled{})

	rec := servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {"pi"}}, "es")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "error de persistencia: locked")
	assert.Empty(t, rec.Header().Get("HX-Trigger"))
}

// Two first answers sent together: the handler serializes them, so exactly one agent is stored.
func TestAgentPromptConcurrentFirstAnswersStoreExactlyOne(t *testing.T) {
	repository := &fakeRepository{}
	router := newPromptRouter(t, repository, allInstalled{})

	var wg sync.WaitGroup
	for _, runtime := range []string{"pi", "claude", "cursor"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			servePrompt(router, http.MethodPost, "/agent-settings/prompt", url.Values{"runtime": {runtime}}, "es")
		}()
	}
	wg.Wait()

	stored := repository.snapshot()
	require.NotNil(t, stored.Runtime, "one agent is stored")
}

func TestAgentPromptIsNotMountedWithoutItsWiring(t *testing.T) {
	h := newHarness(t, &fakeRepository{})

	rec := h.get(t, "/agent-settings/prompt")

	require.Equal(t, http.StatusNotFound, rec.Code, "the prompt routes exist only where the prompt is wired")
}
