package inbound

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/models"
)

// terminalSessionsFake tells one session for one task, as the terminal runtime does for a live agent.
type terminalSessionsFake struct {
	taskID  models.TaskID
	session string
}

func (f terminalSessionsFake) SessionOf(taskID models.TaskID) (string, bool) {
	if taskID != f.taskID || f.session == "" {
		return "", false
	}
	return f.session, true
}

// terminalViewFake renders a marker that names the session, in place of the xterm.
func terminalViewFake(sessionID string) templ.Component {
	return templ.Raw("xterm of " + sessionID)
}

// newAgentAreaHandlers builds the detail handlers of a task in the given view mode and status, with the terminal fakes.
func newAgentAreaHandlers(t *testing.T, mode models.AgentViewMode, status models.TaskStatus, session string) (*DetailHandlers, models.Task) {
	t.Helper()
	task := newRunningTaskForTabs(t)
	task.ViewMode = mode
	task.Status = status
	h := newTabsDetailForTest(task, nil, tabsPanelsFake{})
	h.uc.Terminal = terminalSessionsFake{taskID: task.ID, session: session}
	h.uc.TerminalView = terminalViewFake
	return h, task
}

func TestAgentAreaShowsTheTerminalOfATerminalTaskWithItsSession(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusRunning, "sess-9")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, `id="task-agent-area-s1"`)
	assert.Contains(t, body, "xterm of sess-9")
	assert.NotContains(t, body, `hx-trigger="every`, "a live terminal does not refresh")
}

func TestAgentAreaOfAStartingTerminalTaskRefreshesItselfWithMorph(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusStarting, "")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	body := recorder.Body.String()
	assert.Contains(t, body, `hx-get="/tasks/`+task.ID.String()+`/agent-area?scope=s1"`)
	assert.Contains(t, body, `hx-trigger="every 1s"`)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`, "the placeholder morphs its area, as AGENTS.md section 3.5 requires")
	assert.Contains(t, body, `hx-sync="this:replace"`)
}

func TestAgentAreaOfAChatTaskNeverShowsATerminal(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeChat, models.StatusRunning, "sess-9")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	body := recorder.Body.String()
	assert.NotContains(t, body, "xterm of")
	assert.Contains(t, body, `id="task-transcript-scroll-s1"`)
}

func TestTerminalTaskWithoutTheTerminalPortKeepsTheChat(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusRunning, "sess-9")
	h.uc.Terminal = nil

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	body := recorder.Body.String()
	assert.NotContains(t, body, "xterm of")
	assert.Contains(t, body, `id="task-transcript-scroll-s1"`)
}

func TestAgentAreaIgnoresAScopeThatIsNotGenerated(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusRunning, "sess-9")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=a%22onmouseover%3D1")

	body := recorder.Body.String()
	assert.NotContains(t, body, "onmouseover")
	assert.Contains(t, body, `id="task-agent-area-`)
}

func TestTaskPageRendersTheTerminalInItsAgentArea(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusRunning, "sess-9")

	var out string
	for _, route := range h.Tabs() {
		if route.Name != TaskDetailRouteName {
			continue
		}
		ctx := inLanguage(i18n.En)
		var b strings.Builder
		require.NoError(t, route.Render(ctx, dock.Params{"id": task.ID.String()}).Render(ctx, &b))
		out = b.String()
	}

	assert.Contains(t, out, "xterm of sess-9")
	assert.NotContains(t, out, `data-composer-input`)
}

// defaultViewModeFake resolves every task that has no mode of its own to the given one, as the lifecycle does with
// the default agent mode of the user.
type defaultViewModeFake struct{ mode models.AgentViewMode }

func (f defaultViewModeFake) EffectiveViewMode(_ context.Context, task models.Task) models.AgentViewMode {
	if task.ViewMode != "" {
		return task.ViewMode
	}
	return f.mode
}

func TestAgentAreaOfATaskWithoutModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, "", models.StatusRunning, "sess-9")
	h.uc.ViewModes = defaultViewModeFake{mode: models.AgentViewModeTerminal}

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "xterm of sess-9", "a task without a mode takes the default of the moment")
}

func TestAgentAreaOfATaskWithItsOwnModeIgnoresTheDefault(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeChat, models.StatusRunning, "sess-9")
	h.uc.ViewModes = defaultViewModeFake{mode: models.AgentViewModeTerminal}

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/agent-area?scope=s1")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "xterm of sess-9")
}
