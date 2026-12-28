package di_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
	"iworkflow/internal/modules/bots/presentation/state"
)

// answerServer is an OpenAI-compatible provider that answers text to every request. It stands for the model of a bot, so a
// run can finish without a network.
func answerServer(t *testing.T, text string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": text}}},
		})
	}))
	t.Cleanup(server.Close)
	return server
}

// scheduleBot stores an OpenAI-compatible provider at baseURL and a bot that uses it, and returns the bot's id.
func scheduleBot(t *testing.T, ctx context.Context, module *di.Module, baseURL string) string {
	t.Helper()
	_, err := module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: baseURL, Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: providers[0].ID(), Model: "llama3"}, Workdir: t.TempDir(),
	})
	require.NoError(t, err)
	return bot.ID()
}

// setPaused pauses or resumes the bot, keeping the rest of its settings.
func setPaused(t *testing.T, ctx context.Context, module *di.Module, botID string, paused bool) {
	t.Helper()
	bot, err := module.GetBot.Execute(ctx, botID)
	require.NoError(t, err)
	_, err = module.UpdateBot.Execute(ctx, botID, models.BotSpec{
		Name: bot.Name(), SystemPrompt: bot.SystemPrompt(), Chat: bot.Chat(), Embedding: bot.Embedding(), Effort: bot.Effort(),
		Workdir: bot.Workdir(), Toolsets: bot.Toolsets(), Paused: paused,
	})
	require.NoError(t, err)
}

// call sends one request to the routes and returns the status and the body.
func call(r http.Handler, method string, target string, form url.Values) (int, string) {
	req := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// serve is call for a request that must be answered with the screen: every answer of the schedules is a 200.
func serve(t *testing.T, r http.Handler, method string, target string, form url.Values) string {
	t.Helper()
	code, body := call(r, method, target, form)
	require.Equal(t, http.StatusOK, code, "%s %s", method, target)
	return body
}

// schedulesOf lists the schedules of the bot through the use case.
func schedulesOf(t *testing.T, ctx context.Context, module *di.Module, botID string) []application.ScheduleView {
	t.Helper()
	views, err := module.Schedules.List.Execute(ctx, botID)
	require.NoError(t, err)
	return views
}

// The schedules screen lists the bot's schedules, creates one, keeps what was typed when a save is refused, edits it, pauses,
// resumes and deletes it. Each answer is the screen itself, with the outcome in its notice place.
func TestBotSchedulesCreateEditPauseResumeAndDelete(t *testing.T) {
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID + "/schedules"

	empty := serve(t, r, http.MethodGet, base+"/screen", nil)
	assert.Contains(t, empty, "data-bot-schedules")
	assert.Contains(t, empty, "No schedules yet")
	assert.Contains(t, empty, `hx-swap="morph:outerHTML"`)

	created := serve(t, r, http.MethodPost, base+"/save", url.Values{
		"name": {"Resumen diario"}, "prompt": {"Resume el día"}, "when": {"every day at 9:00"},
	})
	assert.Contains(t, created, "Schedule created.")
	assert.Contains(t, created, "Resumen diario")
	views := schedulesOf(t, ctx, module, botID)
	require.Len(t, views, 1)
	scheduleID := views[0].Schedule.ID()
	assert.False(t, views[0].NextRun.IsZero(), "an active recurring schedule has a next run")

	refused := serve(t, r, http.MethodPost, base+"/save", url.Values{
		"name": {""}, "prompt": {"Typed prompt"}, "when": {"every day at 9:00"},
	})
	assert.Contains(t, refused, "the name is required", "a refused save says what is wrong")
	assert.Contains(t, refused, "Typed prompt", "a refused save keeps what was typed")
	assert.Len(t, schedulesOf(t, ctx, module, botID), 1, "a refused save stores nothing")

	edited := serve(t, r, http.MethodPost, base+"/save", url.Values{
		"schedule_id": {scheduleID}, "name": {"Resumen"}, "prompt": {"Nuevo texto"}, "when": {"every day at 10:00"},
	})
	assert.Contains(t, edited, "Schedule saved.")
	assert.Equal(t, "Resumen", schedulesOf(t, ctx, module, botID)[0].Schedule.Name())

	paused := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/pause", nil)
	assert.Contains(t, paused, "Schedule paused.")
	assert.True(t, schedulesOf(t, ctx, module, botID)[0].Schedule.Paused())

	resumed := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/resume", nil)
	assert.Contains(t, resumed, "Schedule resumed.")
	assert.False(t, schedulesOf(t, ctx, module, botID)[0].Schedule.Paused())

	deleted := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/delete", nil)
	assert.Contains(t, deleted, "Schedule deleted.")
	assert.Empty(t, schedulesOf(t, ctx, module, botID))
}

// Run now starts a run only while the scheduler runs and the bot is not paused, and the screen says why not. A run that
// ends shows in the history with its state and its output; stopping a run that is not in progress says so.
func TestBotSchedulesRunNowAndStopReportWhatHappens(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, answerServer(t, "hecho").URL)
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID + "/schedules"
	serve(t, r, http.MethodPost, base+"/save", url.Values{"name": {"Hoy"}, "prompt": {"Di hola"}, "when": {"every day at 9:00"}})
	scheduleID := schedulesOf(t, ctx, module, botID)[0].Schedule.ID()

	refused := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/run", nil)
	assert.Contains(t, refused, "The scheduler is not running", "without the scheduler a run cannot start")

	done := make(chan error, 1)
	go func() { done <- module.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	require.Eventually(t, module.Scheduler.Running, 5*time.Second, 5*time.Millisecond, "the scheduler never started")

	setPaused(t, ctx, module, botID, true)
	pausedAnswer := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/run", nil)
	assert.Contains(t, pausedAnswer, "The bot is paused", "a paused bot does not run its schedules")
	setPaused(t, ctx, module, botID, false)

	started := serve(t, r, http.MethodPost, base+"/"+scheduleID+"/run", nil)
	assert.Contains(t, started, "Run started.")
	require.Eventually(t, func() bool {
		code, body := call(r, http.MethodGet, base+"/live", nil)
		return code == http.StatusOK && strings.Contains(body, "Succeeded")
	}, 10*time.Second, 20*time.Millisecond, "the run never reached the history as succeeded")

	history := serve(t, r, http.MethodGet, base+"/live", nil)
	assert.Contains(t, history, "hecho", "the output of the run is kept in the history")
	assert.Contains(t, history, "Hoy", "each run names its schedule")
	assert.NotContains(t, history, "<html", "the history is a fragment, not a page")

	stopped := serve(t, r, http.MethodPost, base+"/executions/no-such-run/stop", nil)
	assert.Contains(t, stopped, "That run is no longer in progress.")
}

// The stored text of a schedule is untrusted output: a name or a prompt holding markup reaches the page escaped, and an
// empty history is a fragment that says so.
func TestBotSchedulesEscapeStoredTextAndSayWhenThereIsNoHistory(t *testing.T) {
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID + "/schedules"

	history := serve(t, r, http.MethodGet, base+"/live", nil)
	assert.Contains(t, history, "No runs yet")
	assert.NotContains(t, history, "data-bot-schedules", "the history answer is its own content, not the screen")

	page := serve(t, r, http.MethodPost, base+"/save", url.Values{
		"name": {`<img src=x onerror="alert(1)">`}, "prompt": {`<script>alert(2)</script>`}, "when": {"every day at 9:00"},
	})
	assert.NotContains(t, page, `<img src=x`, "a stored name is escaped")
	assert.NotContains(t, page, `<script>alert(2)`, "a stored prompt is escaped")
	assert.Contains(t, page, "&lt;img src=x", "the name is shown as text")
}

// The bot's shell lists its knowledge and automations tabs beside the others, and each tab answers with its panel.
func TestBotShellListsItsKnowledgeAndAutomationsTabs(t *testing.T) {
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:9/v1")
	r := chi.NewRouter()
	module.Routes(r)

	shell := serve(t, r, http.MethodGet, state.BotTabURL(botID, state.BotTabSettings), nil)
	assert.Contains(t, shell, state.BotTabURL(botID, state.BotTabKnowledge))
	assert.Contains(t, shell, state.BotTabURL(botID, state.BotTabAutomations))
	assert.Contains(t, serve(t, r, http.MethodGet, state.BotTabURL(botID, state.BotTabKnowledge), nil), "data-bot-memory")
	assert.Contains(t, serve(t, r, http.MethodGet, state.BotTabURL(botID, state.BotTabKnowledge), nil), "data-bot-skills")
	assert.Contains(t, serve(t, r, http.MethodGet, state.BotTabURL(botID, state.BotTabAutomations), nil), "data-bot-schedules")
}
