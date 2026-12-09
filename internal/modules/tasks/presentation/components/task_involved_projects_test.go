package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestTaskInvolvedProjectsListsEveryProjectWithItsBaseBranch(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{InvolvedProjects: []state.InvolvedProject{
		{Name: "api", Branch: "origin/develop", Primary: true},
		{Name: "web", Branch: "main"},
	}}

	body := renderRelatedIn(t, i18n.En, components.TaskInvolvedProjects(view))

	assert.Contains(t, body, "data-involved-projects")
	assert.Contains(t, body, "Involved projects")
	assert.Contains(t, body, "api")
	assert.Contains(t, body, "origin/develop")
	assert.Contains(t, body, "web")
	assert.Contains(t, body, "main")
	assert.Equal(t, 1, countOf(body, "data-involved-primary"), "only the primary project is marked")
}

func TestTaskInvolvedProjectsRendersNothingForASingleProjectTask(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{}

	assert.Empty(t, renderRelatedIn(t, i18n.En, components.TaskInvolvedProjects(view)))
}

func TestTaskInvolvedProjectsIsLocalised(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{InvolvedProjects: []state.InvolvedProject{{Name: "api", Primary: true}, {Name: "web"}}}

	assert.Contains(t, renderRelatedIn(t, i18n.Es, components.TaskInvolvedProjects(view)), "Proyectos involucrados")
}
