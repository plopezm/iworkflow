package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/application"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

// extraWorkspace is an extra project of a multi-project task: its own repository and base branch, the branch of the task.
const extraWorkspace = "ws-web"

func withExtraProject(f *fixture) {
	f.tasks.extras = map[string]*models.TaskSource{extraWorkspace: {
		RepoPath:    "/repo-web",
		Branch:      "iwf/feature",
		BaseBranch:  "develop",
		Title:       "Mi tarea",
		Description: "Prompt de la tarea",
	}}
	f.client.branches["develop"] = true
}

func TestGetTaskMergeRequestForReadsTheRequestOfThatProject(t *testing.T) {
	f := newFixture(t)
	withExtraProject(f)
	found := mergeRequest(7, "opened")
	f.client.findResult = &found

	status, err := application.NewGetTaskMergeRequest(f.resolver()).ExecuteFor(context.Background(), taskID, extraWorkspace)

	require.NoError(t, err)
	require.NotNil(t, status)
	require.Equal(t, []string{extraWorkspace}, f.tasks.asked)
}

func TestGetTaskMergeRequestWithoutWorkspaceStaysOnThePrimaryProject(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil

	_, err := application.NewGetTaskMergeRequest(f.resolver()).Execute(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, []string{""}, f.tasks.asked)
}

func TestCreateOpensTheRequestOfTheChosenProjectFromItsOwnBase(t *testing.T) {
	f := newFixture(t)
	withExtraProject(f)
	f.client.findResult = nil
	input := createInput("")
	input.WorkspaceID = extraWorkspace

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), input)

	require.NoError(t, err)
	require.Equal(t, []string{extraWorkspace}, f.tasks.asked)
	require.Equal(t, [][2]string{{"iwf/feature", "develop"}}, f.remote.ensureCalls)
	require.Equal(t, "develop", f.client.created[0].TargetBranch)
}

func TestMergeForMergesTheRequestOfThatProjectAndPushesItsRepository(t *testing.T) {
	f := newFixture(t)
	withExtraProject(f)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, extraWorkspace, false, false)

	require.NoError(t, err)
	require.Equal(t, []uint64{7}, f.client.merged)
	require.Equal(t, "/repo-web", f.remote.publishes[0].repo)
}

func TestPushTaskBranchForPublishesTheRepositoryOfThatProject(t *testing.T) {
	f := newFixture(t)
	withExtraProject(f)

	err := application.NewPushTaskBranch(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, extraWorkspace)

	require.NoError(t, err)
	require.Equal(t, []publishCall{{repo: "/repo-web", branch: "iwf/feature", project: project, token: token}}, f.remote.publishes)
}
