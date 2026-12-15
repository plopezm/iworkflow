package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/models"
)

// subagentsReaderFake answers the subagents of a task and counts the reads.
type subagentsReaderFake struct {
	list  []models.SubagentTask
	err   error
	calls int
}

func (f *subagentsReaderFake) Execute(_ context.Context, _ models.TaskID) ([]models.SubagentTask, error) {
	f.calls++
	return f.list, f.err
}

// getSubagentsPanel reads the subagents panel of a task in one language and returns the answer.
func getSubagentsPanel(t *testing.T, reader *subagentsReaderFake, locale i18n.Locale, target string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewDetailHandlers(DetailUseCases{Subagents: reader}, time.Now)
	router := chi.NewRouter()
	h.Mount(router)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req = req.WithContext(inLanguage(locale))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// subagentsOfTheTask is a running subagent with a label and some activity, and a finished one without a label.
func subagentsOfTheTask() []models.SubagentTask {
	label := "tests"
	prompt := "revisa los tests"
	return []models.SubagentTask{
		{
			ID:        "s1",
			Agent:     "claude",
			Label:     &label,
			Prompt:    &prompt,
			Status:    models.SubagentRunning,
			Turns:     3,
			ToolCalls: 2,
			Thread:    []models.SubagentThreadItem{models.SubagentText{Text: "mirando auth"}},
		},
		{ID: "s2", Agent: "pi", Status: models.SubagentCompleted},
	}
}

func TestSubagentsPanelListsEachSubagentWithItsStatusAndActivity(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	rec := getSubagentsPanel(t, reader, i18n.Es, "/tasks/"+id+"/subagents-body?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, reader.calls)
	assert.Contains(t, rec.Body.String(), `id="task-subagents-body-abc123"`)
	assert.Contains(t, rec.Body.String(), "claude · tests", "the agent and its label")
	assert.Contains(t, rec.Body.String(), "Ejecutando", "the status of the running subagent")
	assert.Contains(t, rec.Body.String(), "3 turnos · 2 herramientas")
	assert.Contains(t, rec.Body.String(), "Completado", "the status of the finished subagent")
}

// The panel refreshes itself while it stays open, as the transcript does, and keeps the scope.
func TestSubagentsPanelRefreshesWhileItStaysOpenAndKeepsTheScope(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/"+id+"/subagents-body?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `hx-get="/tasks/`+id+`/subagents-body?scope=abc123"`)
	assert.Contains(t, rec.Body.String(), `hx-trigger="sse:activity[event.detail.data==&#39;`+id+`&#39;] from:body delay:300ms, sse:reset from:body delay:300ms"`)
	assert.Contains(t, rec.Body.String(), `hx-swap="morph:outerHTML"`, "a refresh morphs the panel so the reader's scroll and focus survive")
	assert.Contains(t, rec.Body.String(), `hx-sync="this:replace"`, "a slow refresh never overwrites a newer one")
}

// Each card opens its subagent in a tab of its own: it is a dock link, not an in-panel selection, and the panel
// shows no log beside the cards.
func TestSubagentCardsOpenTheirSubagentInATabOfItsOwn(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/"+id+"/subagents-body?scope=abc123")

	body := rec.Body.String()
	assert.Contains(t, body, `data-dock-path="/tasks/`+id+`/subagents/s1"`)
	assert.Contains(t, body, `data-dock-path="/tasks/`+id+`/subagents/s2"`)
	assert.Contains(t, body, `data-dock-title="claude · tests"`)
	assert.NotContains(t, body, "revisa los tests", "the prompt and the log live in the tab, not in the panel")
	assert.NotContains(t, body, "mirando auth")
}

func renderSubagentTab(t *testing.T, reader *subagentsReaderFake, locale i18n.Locale, subagent string) (string, string) {
	t.Helper()
	id := newDiffTaskForTest(t).ID.String()
	h := NewDetailHandlers(DetailUseCases{Subagents: reader}, time.Now)
	var route dock.Route
	for _, candidate := range h.Tabs() {
		if candidate.Name == TaskSubagentRouteName {
			route = candidate
		}
	}
	require.NotNil(t, route.Render, "the subagent tab route is registered")
	ctx := inLanguage(locale)
	params := dock.Params{"id": id, "subagent": subagent}
	var out strings.Builder
	require.NoError(t, route.Render(ctx, params).Render(ctx, &out))
	return route.Title(ctx, params), out.String()
}

// The tab of a subagent shows its info on top and its whole log below, and is named after the subagent.
func TestSubagentTabShowsItsInfoAndItsLog(t *testing.T) {
	t.Parallel()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	title, body := renderSubagentTab(t, reader, i18n.En, "s1")

	assert.Equal(t, "claude · tests", title)
	assert.Contains(t, body, "Running", "its status")
	assert.Contains(t, body, "3 turns · 2 tools")
	assert.Contains(t, body, "revisa los tests", "its prompt")
	assert.Contains(t, body, "mirando auth", "its log")
	assert.Less(t, strings.Index(body, "Running"), strings.Index(body, "mirando auth"), "the info is above the log")
}

// The tab refreshes itself while it stays open, through its own body address, and morphs instead of replacing.
func TestSubagentTabRefreshesWhileItStaysOpen(t *testing.T) {
	t.Parallel()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	_, body := renderSubagentTab(t, reader, i18n.En, "s1")

	assert.Contains(t, body, `/subagent-log/s1?scope=`)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `sse:activity[event.detail.data==`)
}

// The body the tab asks for is the same page, for the subagent the address names.
func TestSubagentLogBodyAnswersThePageOfOneSubagent(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/"+id+"/subagent-log/s2?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="subagent-log-body-abc123"`)
	assert.NotContains(t, rec.Body.String(), "revisa los tests", "the log is the one of s2, not of s1")
	assert.Contains(t, rec.Body.String(), "Completed")
}

// A subagent that left the list, or a task that cannot be read, is said in place and the tab keeps a plain title.
func TestSubagentTabSaysSoWhenTheSubagentIsGoneOrUnreadable(t *testing.T) {
	t.Parallel()

	title, body := renderSubagentTab(t, &subagentsReaderFake{list: subagentsOfTheTask()}, i18n.En, "gone")
	assert.Equal(t, "Subagent", title)
	assert.Contains(t, body, "This subagent is no longer in the list of the task.")

	title, body = renderSubagentTab(t, &subagentsReaderFake{err: errors.New("la tarea no existe")}, i18n.En, "s1")
	assert.Equal(t, "Subagent", title)
	assert.Contains(t, body, "la tarea no existe")
}

func TestSubagentsPanelSaysSoWhenTheAgentLaunchedNone(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()

	rec := getSubagentsPanel(t, &subagentsReaderFake{}, i18n.Es, "/tasks/"+id+"/subagents-body?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Este agente no ha lanzado subagentes.")
}

func TestSubagentsOfAnUnknownTaskShowTheErrorInPlace(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{err: errors.New("la tarea no existe")}

	rec := getSubagentsPanel(t, reader, i18n.Es, "/tasks/"+id+"/subagents-body?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "la tarea no existe")
	assert.Contains(t, rec.Body.String(), "text-error")
}

func TestSubagentsOfAnInvalidIdentifierDoNotReadTheRuntime(t *testing.T) {
	t.Parallel()
	reader := &subagentsReaderFake{}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/no-es-un-uuid/subagents-body")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, reader.calls)
	assert.Contains(t, rec.Body.String(), "text-error")
}

// A tool call that is still running and failed shows both badges, with its arguments and its output.
func TestSubagentsPanelShowsARunningToolCallAndItsError(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	args := `{"path":"auth.rs"}`
	output := "permission denied"
	reader := &subagentsReaderFake{list: []models.SubagentTask{{
		ID:     "s1",
		Agent:  "claude",
		Status: models.SubagentFailed,
		Thread: []models.SubagentThreadItem{models.SubagentTool{Name: "read", Args: &args, Running: true, IsError: true, Output: &output}},
	}}}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/"+id+"/subagent-log/s1?scope=abc123")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `badge-info">running<`, "the call is still running")
	assert.Contains(t, rec.Body.String(), `badge-error">error<`, "the call failed")
	assert.Contains(t, rec.Body.String(), `{&#34;path&#34;:&#34;auth.rs&#34;}`, "the arguments of the call")
	assert.Contains(t, rec.Body.String(), "permission denied", "the output of the call")
}

// The team view is served as a body that refreshes itself, never as a dialog: the Subagents tab holds it.
func TestSubagentsAreServedAsATeamViewAndNeverAsADialog(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	reader := &subagentsReaderFake{list: subagentsOfTheTask()}

	for _, target := range []string{"/tasks/" + id + "/subagents-body?scope=abc123", "/tasks/" + id + "/subagents-body?body=1&scope=abc123"} {
		rec := getSubagentsPanel(t, reader, i18n.En, target)

		assert.NotContains(t, rec.Body.String(), `role="dialog"`, target)
		assert.Contains(t, rec.Body.String(), `id="task-subagents-body-abc123"`, target)
		assert.Contains(t, rec.Body.String(), "tool calls", "the totals of the team")
	}
}

func TestSubagentsListShowsTheWorkingOnesFirst(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	list := subagentsOfTheTask()
	list[0], list[1] = list[1], list[0] // the finished one arrives first
	reader := &subagentsReaderFake{list: list}

	rec := getSubagentsPanel(t, reader, i18n.En, "/tasks/"+id+"/subagents-body?body=1")

	assert.Less(t, strings.Index(rec.Body.String(), "claude · tests"), strings.Index(rec.Body.String(), "Completed"))
}

// The team of a task is a tab of the central dock of its own, named after the subagents, with the cards in it.
func TestTheTeamIsATabOfTheDock(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	h := NewDetailHandlers(DetailUseCases{Subagents: &subagentsReaderFake{list: subagentsOfTheTask()}}, time.Now)
	var route dock.Route
	for _, candidate := range h.Tabs() {
		if candidate.Name == TaskSubagentsRouteName {
			route = candidate
		}
	}
	require.NotNil(t, route.Render, "the team tab route is registered")
	ctx := inLanguage(i18n.Es)
	params := dock.Params{"id": id}
	var out strings.Builder
	require.NoError(t, route.Render(ctx, params).Render(ctx, &out))

	assert.Equal(t, "/tasks/{id}/subagents", route.Pattern)
	assert.Equal(t, "Subagentes", route.Title(ctx, params))
	assert.Contains(t, out.String(), `data-dock-path="/tasks/`+id+`/subagents/s1"`, "each card opens the log of its subagent")
	assert.Contains(t, out.String(), `/subagents-body?scope=`, "the tab refreshes through the body address")
}
