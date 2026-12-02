package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Each other workspace is one pick: edit when it is an editable project, read when it is only related, none otherwise.
// The primary (the task's own workspace) is never a pick, because the primary card holds it.
func TestProjectPicksGiveEachOtherWorkspaceItsMode(t *testing.T) {
	t.Parallel()
	workspaces := []dto.WorkspaceOptionDTO{
		{ID: "own", Name: "app"},
		{ID: "api", Name: "api", Path: "/repos/api"},
		{ID: "web", Name: "web", Path: "/repos/web"},
		{ID: "docs", Name: "docs", Path: "/repos/docs"},
	}
	related := state.RelatedProjectChoices(workspaces, "own", []string{"api", "web"})
	projects := state.ProjectChoices(workspaces, "own", []string{"web"})

	picks := state.ProjectPicks(related, projects)

	assert.Equal(t, []state.ProjectPick{
		{ID: "own", Name: "app", Primary: true, Mode: state.ProjectModeNone},
		{ID: "api", Name: "api", Path: "/repos/api", Mode: state.ProjectModeRead},
		{ID: "web", Name: "web", Path: "/repos/web", Mode: state.ProjectModeEdit},
		{ID: "docs", Name: "docs", Path: "/repos/docs", Mode: state.ProjectModeNone},
	}, picks)
}

// A project that is both related and editable is an editable project: the editable choice wins, as in the domain.
func TestProjectPicksPreferTheEditableModeWhenBothAreChosen(t *testing.T) {
	t.Parallel()
	workspaces := []dto.WorkspaceOptionDTO{{ID: "own", Name: "app"}, {ID: "api", Name: "api"}}

	picks := state.ProjectPicks(
		state.RelatedProjectChoices(workspaces, "own", []string{"api"}),
		state.ProjectChoices(workspaces, "own", []string{"api"}),
	)

	assert.Equal(t, []state.ProjectPick{
		{ID: "own", Name: "app", Primary: true},
		{ID: "api", Name: "api", Mode: state.ProjectModeEdit},
	}, picks)
}

func TestHasOtherProjectsIgnoresThePrimary(t *testing.T) {
	t.Parallel()

	assert.False(t, state.HasOtherProjects([]state.ProjectPick{{ID: "own", Primary: true}}))
	assert.True(t, state.HasOtherProjects([]state.ProjectPick{{ID: "own", Primary: true}, {ID: "api"}}))
}

func TestChosenCountCountsTheReadAndEditPicks(t *testing.T) {
	t.Parallel()
	picks := []state.ProjectPick{{ID: "a", Mode: state.ProjectModeRead}, {ID: "b"}, {ID: "c", Mode: state.ProjectModeEdit}}

	assert.Equal(t, 2, state.ChosenCount(picks))
}

func TestWorkspaceNameFindsTheWorkspaceOrIsEmpty(t *testing.T) {
	t.Parallel()
	workspaces := []dto.WorkspaceOptionDTO{{ID: "api", Name: "api"}}

	assert.Equal(t, "api", state.WorkspaceName(workspaces, "api"))
	assert.Equal(t, "", state.WorkspaceName(workspaces, "missing"))
}
