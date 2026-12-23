package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// A task reset to Backlog has no Actions tab, so its stored btw questions are reached from the backlog body.
func TestBacklogViewOffersTheBtwQuestionsEntryWhenTheTaskHasQuestions(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Scope: "s1", Task: dto.TaskDTO{ID: editTaskID, Prompt: "p"}, BtwList: state.BtwListSummary{Offered: true}}

	html := renderIn(t, i18n.Es, components.BacklogView(view))

	assert.Contains(t, html, `data-dock-path="/tasks/`+editTaskID+`/questions"`)
}

func TestBacklogViewHasNoBtwEntryWithoutQuestions(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Scope: "s1", Task: dto.TaskDTO{ID: editTaskID, Prompt: "p"}}

	html := renderIn(t, i18n.Es, components.BacklogView(view))

	assert.NotContains(t, html, "/questions")
}
