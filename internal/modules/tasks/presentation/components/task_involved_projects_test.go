package components_test

import (
	"strings"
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

// Each project is one row: its name first, then the primary badge, and its base branch as a chip on the right.
func TestTaskInvolvedProjectsRowsHoldNameAndBaseBranchChip(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{InvolvedProjects: []state.InvolvedProject{
		{Name: "api", Branch: "origin/develop", Primary: true},
		{Name: "web", Branch: "main"},
	}}

	body := renderRelatedIn(t, i18n.En, components.TaskInvolvedProjects(view))

	assert.Equal(t, 2, countOf(body, `<li class="involved-project">`))
	assert.Equal(t, 2, countOf(body, `<code class="involved-project-branch">`), "one base branch chip per project")
	assert.Contains(t, body, `<code class="involved-project-branch">origin/develop</code>`)
	assert.Contains(t, body, `<code class="involved-project-branch">main</code>`)
	// The name and the primary badge share a head, so the chip can sit alone on the right.
	assert.Contains(t, body, `<div class="involved-project-main"><span class="involved-project-name">api</span> <span class="badge" data-involved-primary>`)
	assert.Less(t, strings.Index(body, `involved-project-name">api<`), strings.Index(body, `involved-project-branch">origin/develop<`), "the chip comes after the name")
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
