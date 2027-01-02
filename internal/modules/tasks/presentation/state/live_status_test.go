package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Rule: a live fragment of a terminal task asks for its current state when it is processed (trigger "load"), as well as
// on each event of the page stream. The events the agent reports while the page is still being processed are not
// replayed to listeners that do not exist yet, so the fragment must not wait for the next event to catch up.
func TestLiveAttrsOfATerminalTaskAskForItsStateWhenProcessed(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{ViewMode: state.ViewModeTerminal, Task: dto.TaskDTO{ID: "t-1"}}

	attrs := state.LiveAttrs(view, "/tasks/t-1/status?scope=sc1")

	assert.Equal(t, "load, "+state.ActivityTrigger("t-1"), attrs["hx-trigger"])
	assert.Equal(t, "/tasks/t-1/status?scope=sc1", attrs["hx-get"])
}

// Rule: a chat task refreshes its status badge and its actions the same way a terminal task does. A chat task starts from
// the Iniciar button of a page the stream is already watching, so its badge and its Finalizar must follow the stream too.
func TestLiveAttrsOfAChatTaskAskForItsStateWhenProcessed(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{ViewMode: "chat", Task: dto.TaskDTO{ID: "t-1"}}

	attrs := state.LiveAttrs(view, "/tasks/t-1/status?scope=sc1")

	assert.Equal(t, "load, "+state.ActivityTrigger("t-1"), attrs["hx-trigger"])
	assert.Equal(t, "/tasks/t-1/status?scope=sc1", attrs["hx-get"])
	assert.Equal(t, "morph:innerHTML", attrs["hx-swap"])
	assert.Equal(t, "this:replace", attrs["hx-sync"])
	assert.Contains(t, attrs, "data-live-refresh", "the morph hook keeps open panels inside a chat task too")
}
