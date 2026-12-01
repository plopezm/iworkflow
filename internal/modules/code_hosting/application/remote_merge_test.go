package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/application"
	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/inbound"
)

func boundRemoteMerge(f *fixture) *application.RemoteMerge {
	remote := application.NewRemoteMerge()
	remote.Bind(application.NewMergeTaskMergeRequest(f.resolver(), f.remote))
	return remote
}

func TestUnboundRemoteMergeReportsNoOpenRequest(t *testing.T) {
	f := newFixture(t)

	outcome, err := application.NewRemoteMerge().MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
	require.Empty(t, f.client.merged)
}

func TestBoundRemoteMergeOnlyCleansUpAnOpenRequestWithPendingCommits(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
	require.Empty(t, f.client.merged, "the request stays as the provider has it")
	require.Empty(t, f.remote.publishes)
}

func TestBoundRemoteMergeReportsAlreadyUploadedForAnOpenRequestWithTheWholeBranch(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome, "everything is on the request: only the worktree is cleaned")
	require.Empty(t, f.client.merged, "the open request is left open")
	require.Empty(t, f.remote.publishes)
}

func TestPreviewReportsCleanupOnlyForAnOpenRequestWithTheWholeBranch(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	outcome, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
}

func TestPreviewReportsBranchDiffersForAnOpenRequestWithPendingCommits(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead

	outcome, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeBranchDiffers, outcome)
}

func TestBoundRemoteMergeOnlyCleansUpAnOpenRequestWhenTheBranchCannotBeRead(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.headErr = codeerrors.Git("sin rama")

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
	require.Empty(t, f.client.merged)
	require.Empty(t, f.remote.publishes)
}

func TestBoundRemoteMergeReportsNoOpenRequestWithoutAnOpenRequest(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
}

func TestBoundRemoteMergeReportsAlreadyMergedWithoutPushingOrMerging(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	f.client.findResult = &merged

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
	require.Empty(t, f.client.merged)
	require.Empty(t, f.remote.publishes, "an already merged request is never pushed")
}

func TestBoundRemoteMergeIntegratesLocallyWhenTheBranchAdvancedAfterTheMerge(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	f.client.findResult = &merged
	f.remote.head = "newer-local-commit"

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome, "a request exists: only the worktree is cleaned")
	require.Empty(t, f.client.merged)
	require.Empty(t, f.remote.publishes)
}

func TestBoundRemoteMergeOnlyCleansUpAMergedRequestWhenTheProviderSendsNoHeadCommit(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	merged.HeadSHA = ""
	f.client.findResult = &merged

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
}

func TestBoundRemoteMergeOnlyCleansUpAMergedRequestWhenTheLocalBranchCannotBeRead(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	f.client.findResult = &merged
	f.remote.headErr = codeerrors.Git("sin rama")

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
}

func TestBoundRemoteMergeKeepsLocalIntegrationForAClosedRequest(t *testing.T) {
	f := newFixture(t)
	closed := mergeRequest(7, "closed")
	f.client.findResult = &closed

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
}

func TestBoundRemoteMergeTreatsTasksWithoutRemoteProviderAsLocal(t *testing.T) {
	f := newFixture(t)
	f.remote.originErr = codeerrors.NoOrigin("/repo")

	outcome, err := boundRemoteMerge(f).MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
}

func TestExecuteIfOpenPropagatesPublishFailures(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead
	f.remote.publishErr = codeerrors.BranchPublishFailed("iwf/feature", "rejected")

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).ExecuteIfOpen(context.Background(), taskID)

	require.Equal(t, codeerrors.BranchPublishFailed("iwf/feature", "rejected"), err)
	require.Nil(t, status)
}

func TestRemoteMergeKeepsTheFirstBinding(t *testing.T) {
	first := newFixture(t)
	second := newFixture(t)
	open := mergeRequest(7, "opened")
	second.client.findResult = &open
	remote := application.NewRemoteMerge()
	remote.Bind(application.NewMergeTaskMergeRequest(first.resolver(), first.remote))
	remote.Bind(application.NewMergeTaskMergeRequest(second.resolver(), second.remote))

	outcome, err := remote.MergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
	require.Empty(t, second.client.merged)
}

func TestPreviewReportsBranchDiffersWhenTheProviderSendsNoHeadCommit(t *testing.T) {
	for _, state := range []string{"opened", "merged"} {
		f := newFixture(t)
		request := mergeRequest(7, state)
		request.HeadSHA = ""
		f.client.findResult = &request

		outcome, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

		require.NoError(t, err, state)
		require.Equal(t, inbound.RemoteMergeBranchDiffers, outcome, state)
	}
}

func TestPreviewReportsBranchDiffersWhenTheBranchCannotBeRead(t *testing.T) {
	for _, state := range []string{"opened", "merged"} {
		f := newFixture(t)
		request := mergeRequest(7, state)
		f.client.findResult = &request
		f.remote.headErr = codeerrors.Git("sin rama")

		outcome, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

		require.NoError(t, err, state)
		require.Equal(t, inbound.RemoteMergeBranchDiffers, outcome, state)
	}
}

func TestPreviewReportsBranchDiffersForAMergedRequestWithAnotherHead(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	f.client.findResult = &merged
	f.remote.head = unpushedHead

	outcome, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeBranchDiffers, outcome)
}

func TestExecuteIfOpenStillPushesAndMergesWhenTheHeadDiffers(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).ExecuteIfOpen(context.Background(), taskID)

	require.NoError(t, err)
	require.NotNil(t, status)
	require.Equal(t, []uint64{7}, f.client.merged)
	require.Len(t, f.remote.publishes, 1)
}

// A repository of a multi-project task is merged through its own workspace: the lookup is asked for it, and the
// source of that project (its path) is the one the request is inspected for.
func TestRemoteMergeForResolvesTheSourceOfTheGivenWorkspace(t *testing.T) {
	f := newFixture(t)
	f.tasks.extras = map[string]*models.TaskSource{"ws-extra": {RepoPath: "/extra", Branch: "iwf/feature", BaseBranch: "develop"}}
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	outcome, err := boundRemoteMerge(f).MergeOpenRequestFor(context.Background(), taskID, "ws-extra")

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeAlreadyMerged, outcome)
	require.Equal(t, []string{"ws-extra"}, f.tasks.asked)
}

// A workspace that is not a project of the task finds no source: nothing is merged remotely, and above all never the
// request of the primary repository.
func TestRemoteMergeForAnUnknownWorkspaceMergesNothing(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	outcome, err := boundRemoteMerge(f).MergeOpenRequestFor(context.Background(), taskID, "ws-unknown")

	require.NoError(t, err)
	require.Equal(t, inbound.RemoteMergeNoOpenRequest, outcome)
	require.Empty(t, f.client.merged)
}

// The calls without a workspace keep asking for the primary repository.
func TestRemoteMergeWithoutAWorkspaceAsksForThePrimaryRepository(t *testing.T) {
	f := newFixture(t)

	_, err := boundRemoteMerge(f).PreviewMergeOpenRequest(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, []string{""}, f.tasks.asked)
}
