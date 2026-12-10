package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/workspaces/application"
	"iworkflow/internal/modules/workspaces/domain/models"
)

func gitWithBranches() *fakeGit {
	git := newFakeGit()
	git.repos["/repo"] = models.GitRepositoryInfo{Root: "/repo", CurrentBranch: "main", HasCommits: true}
	git.listed = map[string][]string{"/repo": {"main", "origin/develop"}}
	return git
}

func TestListBranchChoicesListsWithoutFetching(t *testing.T) {
	git := gitWithBranches()

	choices, err := application.NewListBranchChoices(git).Execute(context.Background(), "/repo", false)

	require.NoError(t, err)
	assert.Equal(t, []string{"main", "origin/develop"}, choices.Branches)
	assert.Empty(t, git.refreshed, "the first listing never fetches")
}

func TestListBranchChoicesFetchesWhenAskedTo(t *testing.T) {
	git := gitWithBranches()

	choices, err := application.NewListBranchChoices(git).Execute(context.Background(), "/repo", true)

	require.NoError(t, err)
	assert.Equal(t, []string{"/repo"}, git.refreshed)
	assert.NoError(t, choices.RefreshErr)
}

func TestListBranchChoicesKeepsTheKnownBranchesWhenTheFetchFails(t *testing.T) {
	git := gitWithBranches()
	git.refreshErr = errors.New("unreachable")

	choices, err := application.NewListBranchChoices(git).Execute(context.Background(), "/repo", true)

	require.NoError(t, err)
	assert.Equal(t, []string{"main", "origin/develop"}, choices.Branches)
	assert.EqualError(t, choices.RefreshErr, "unreachable")
}

func TestListBranchChoicesFailsOutsideARepository(t *testing.T) {
	git := gitWithBranches()

	_, err := application.NewListBranchChoices(git).Execute(context.Background(), "/missing", true)

	require.Error(t, err)
	assert.Empty(t, git.refreshed)
}
