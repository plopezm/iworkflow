package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/application"
	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

func createInput(title string) application.CreateTaskMergeRequestInput {
	return application.CreateTaskMergeRequestInput{TaskID: taskID, Title: title}
}

func TestCreateOpensTheMergeRequestWithTheTaskDefaults(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.client.createdMR = mergeRequest(9, "opened")

	status, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput("  "))

	require.NoError(t, err)
	require.Equal(t, uint64(9), status.MergeRequest.IID)
	require.Equal(t, []models.NewMergeRequest{{
		SourceBranch: "iwf/feature",
		TargetBranch: "main",
		Title:        "Mi tarea",
		Description:  "Prompt de la tarea",
	}}, f.client.created)
	require.Equal(t, [][2]string{{"iwf/feature", "main"}}, f.remote.ensureCalls)
}

func TestCreateUsesTheCustomTitleWhenGiven(t *testing.T) {
	f := newFixture(t)

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput("Título propio"))

	require.NoError(t, err)
	require.Len(t, f.client.created, 1)
	require.Equal(t, "Título propio", f.client.created[0].Title)
}

func TestCreateReusesTheOpenMergeRequestWithoutCreatingAnother(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(4, "opened")
	f.client.findResult = &open

	status, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Equal(t, uint64(4), status.MergeRequest.IID)
	require.Empty(t, f.client.created)
}

func TestCreatePushesAnUnpublishedBranchBeforeCreatingTheMergeRequest(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.client.branches = map[string]bool{"main": true}
	f.client.createdMR = mergeRequest(5, "opened")

	status, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Equal(t, uint64(5), status.MergeRequest.IID)
	require.Equal(t, []publishCall{{repo: "/repo", branch: "iwf/feature", project: project, token: token}}, f.remote.publishes)
	require.Equal(t, []string{"publish"}, *f.events)
}

func TestCreatePushesAnEmptyBranchAfterAddingAnEmptyCommit(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.remote.ensureAdded = true
	f.client.createdMR = mergeRequest(6, "opened")

	status, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Equal(t, uint64(6), status.MergeRequest.IID)
	require.Len(t, f.remote.publishes, 1)
}

func TestCreateFailedPushIsReportedAndNothingIsCreated(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.client.branches = map[string]bool{"main": true}
	f.remote.publishErr = codeerrors.BranchPublishFailed("iwf/feature", "denied")

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.Equal(t, codeerrors.BranchPublishFailed("iwf/feature", "denied"), err)
	require.Empty(t, f.client.created)
}

func TestCreateAMergedPreviousMergeRequestDoesNotBlockANewOne(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(2, "merged")
	f.client.findResult = &merged
	f.client.createdMR = mergeRequest(3, "opened")

	status, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Equal(t, uint64(3), status.MergeRequest.IID)
	require.Len(t, f.client.created, 1)
}

func TestCreateSendsARemoteTrackingBaseWithoutTheRemotePrefix(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.tasks.source.BaseBranch = "origin/develop"
	f.client.branches = map[string]bool{"develop": true, "iwf/feature": true}

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Len(t, f.client.created, 1)
	require.Equal(t, "develop", f.client.created[0].TargetBranch)
}

func TestCreateKeepsEverythingAfterTheRemoteInANestedBaseName(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.tasks.source.BaseBranch = "origin/release/1.0"
	f.client.branches = map[string]bool{"release/1.0": true, "iwf/feature": true}

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.NoError(t, err)
	require.Equal(t, "release/1.0", f.client.created[0].TargetBranch)
}

func TestCreateUnpublishedBaseIsReportedAndNothingIsPushedOrCreated(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.tasks.source.BaseBranch = "origin/develop"
	f.client.branches = map[string]bool{"iwf/feature": true}

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.Equal(t, codeerrors.BaseBranchNotPublished("develop"), err)
	require.Empty(t, f.remote.publishes)
	require.Empty(t, f.client.created)
}

func TestCreateRejectsTheTaskBranchEqualToItsBase(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil
	f.tasks.source.BaseBranch = "origin/iwf/feature"

	_, err := application.NewCreateTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), createInput(""))

	require.Equal(t, codeerrors.SameSourceAndTarget("iwf/feature"), err)
	require.Empty(t, f.client.created)
}

func TestGetTaskMergeRequestReturnsNilWithoutMergeRequest(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil

	status, err := application.NewGetTaskMergeRequest(f.resolver()).Execute(context.Background(), taskID)

	require.NoError(t, err)
	require.Nil(t, status)
	require.Zero(t, f.client.pipelines)
}

func TestGetTaskMergeRequestReturnsTheMergeRequestWithItsPipeline(t *testing.T) {
	f := newFixture(t)
	found := mergeRequest(7, "opened")
	f.client.findResult = &found
	f.client.pipeline = &models.Pipeline{ID: 3, Status: "running", WebURL: "https://git.corp/p/3"}

	status, err := application.NewGetTaskMergeRequest(f.resolver()).Execute(context.Background(), taskID)

	require.NoError(t, err)
	require.NotNil(t, status)
	require.Equal(t, project, status.ProjectPath)
	require.Equal(t, uint64(7), status.MergeRequest.IID)
	require.NotNil(t, status.Pipeline)
	require.Equal(t, uint64(3), status.Pipeline.ID)
}

func TestMergeMergesTheOpenMergeRequest(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.Equal(t, "merged", status.MergeRequest.State)
	require.Equal(t, []uint64{7}, f.client.merged)
}

func TestMergeStillMergesAnOpenRequestThatAlreadyCarriesTheWholeBranch(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.Equal(t, "merged", status.MergeRequest.State, "only the task flow skips it: the merge request panel merges explicitly")
	require.Equal(t, []uint64{7}, f.client.merged)
}

func TestMergePushesTheBranchBeforeMerging(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.Equal(t, []string{"publish", "merge"}, *f.events)
	require.Equal(t, []publishCall{{repo: "/repo", branch: "iwf/feature", project: project, token: token}}, f.remote.publishes)
}

func TestMergeFailedPushPreventsTheMerge(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead
	f.remote.publishErr = codeerrors.BranchPublishFailed("iwf/feature", "rejected")

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).ExecuteIfOpen(context.Background(), taskID)

	require.Equal(t, codeerrors.BranchPublishFailed("iwf/feature", "rejected"), err)
	require.Empty(t, f.client.merged)
}

func TestMergeWithoutOpenMergeRequestMergesNothing(t *testing.T) {
	f := newFixture(t)
	merged := mergeRequest(7, "merged")
	f.client.findResult = &merged

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.Equal(t, codeerrors.MergeRequestNotFound("iwf/feature"), err)
	require.Empty(t, f.client.merged)
	require.Empty(t, f.remote.publishes)
}

func TestExecuteIfOpenReturnsNilWithoutOpenRequest(t *testing.T) {
	f := newFixture(t)
	f.client.findResult = nil

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).ExecuteIfOpen(context.Background(), taskID)

	require.NoError(t, err)
	require.Nil(t, status)
	require.Empty(t, f.remote.publishes)
}

func TestMergeProviderRefusalIsPropagatedWithItsMessage(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead
	f.client.mergeErr = codeerrors.API(models.GitLab, 405, "Branch cannot be merged")

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.Equal(t, codeerrors.API(models.GitLab, 405, "Branch cannot be merged"), err)
}

func TestMergeAPipelineFailureAfterMergingStillReportsTheMerge(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.remote.head = unpushedHead
	f.client.pipelineErr = codeerrors.Network("caído")

	status, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.Equal(t, "merged", status.MergeRequest.State)
	require.Nil(t, status.Pipeline)
}

func TestPushTaskBranchPushesToTheProjectOfTheTask(t *testing.T) {
	f := newFixture(t)

	err := application.NewPushTaskBranch(f.resolver(), f.remote).Execute(context.Background(), taskID)

	require.NoError(t, err)
	require.Equal(t, []publishCall{{repo: "/repo", branch: "iwf/feature", project: project, token: token}}, f.remote.publishes)
}

func TestPushTaskBranchPropagatesThePushFailure(t *testing.T) {
	f := newFixture(t)
	f.remote.publishErr = codeerrors.BranchPublishFailed("iwf/feature", "rejected")

	err := application.NewPushTaskBranch(f.resolver(), f.remote).Execute(context.Background(), taskID)

	require.Equal(t, codeerrors.BranchPublishFailed("iwf/feature", "rejected"), err)
}

func TestPushTaskBranchReportsUnknownTaskAndPushesNothing(t *testing.T) {
	f := newFixture(t)
	f.tasks.source = nil

	err := application.NewPushTaskBranch(f.resolver(), f.remote).Execute(context.Background(), taskID)

	require.Equal(t, codeerrors.TaskNotFound(taskID), err)
	require.Empty(t, f.remote.publishes)
}

func TestCountUnpushedCommitsReadsTheBranchOfTheTask(t *testing.T) {
	f := newFixture(t)
	f.remote.ahead = 3
	f.remote.aheadKnown = true

	count, known, err := application.NewCountUnpushedCommits(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, "")

	require.NoError(t, err)
	require.True(t, known)
	require.Equal(t, 3, count)
}

func TestCountUnpushedCommitsRefreshesTheTrackingRefBeforeCounting(t *testing.T) {
	f := newFixture(t)
	f.remote.aheadKnown = true

	_, _, err := application.NewCountUnpushedCommits(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, "")

	require.NoError(t, err)
	require.Equal(t, []publishCall{{repo: "/repo", branch: "iwf/feature", project: project, token: token}}, f.remote.fetches)
}

func TestCountUnpushedCommitsStillCountsWhenTheRefreshFails(t *testing.T) {
	f := newFixture(t)
	f.remote.fetchErr = codeerrors.Git("unreachable")
	f.remote.ahead = 2
	f.remote.aheadKnown = true

	count, known, err := application.NewCountUnpushedCommits(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, "")

	require.NoError(t, err)
	require.True(t, known)
	require.Equal(t, 2, count)
}

func TestCountUnpushedCommitsPropagatesTheGitFailure(t *testing.T) {
	f := newFixture(t)
	f.remote.aheadErr = codeerrors.Git("boom")

	_, _, err := application.NewCountUnpushedCommits(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, "")

	require.Equal(t, codeerrors.Git("boom"), err)
}

func TestCountUnpushedCommitsReportsUnknownTask(t *testing.T) {
	f := newFixture(t)
	f.tasks.source = nil

	_, _, err := application.NewCountUnpushedCommits(f.resolver(), f.remote).ExecuteFor(context.Background(), taskID, "")

	require.Equal(t, codeerrors.TaskNotFound(taskID), err)
}

func TestMergePassesTheRemoveSourceBranchChoiceToTheProvider(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, true, false)

	require.NoError(t, err)
	require.Equal(t, []bool{true}, f.client.removeBranch)
}

type recordedMerge struct {
	taskID   string
	provider models.HostingProvider
	project  string
	request  models.MergeRequest
}

type fakeMergedObserver struct {
	merges []recordedMerge
	err    error
}

func (o *fakeMergedObserver) MergeRequestMerged(_ context.Context, taskID string, provider models.HostingProvider, project string, request models.MergeRequest) error {
	o.merges = append(o.merges, recordedMerge{taskID: taskID, provider: provider, project: project, request: request})
	return o.err
}

func TestMergeTellsTheObserverAboutTheMergedRequest(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergedMR = mergeRequest(7, "merged")
	observer := &fakeMergedObserver{}
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(observer)

	_, err := merge.Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.NoError(t, merge.WaitNotifications(context.Background()))
	require.Len(t, observer.merges, 1)
	require.Equal(t, taskID, observer.merges[0].taskID)
	require.Equal(t, project, observer.merges[0].project, "the observer must learn which project the request belongs to")
	require.Equal(t, uint64(7), observer.merges[0].request.IID)
	require.Equal(t, "merged", observer.merges[0].request.State)
}

func TestMergeStandsWhenTheObserverFails(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergedMR = mergeRequest(7, "merged")
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(&fakeMergedObserver{err: errors.New("jira down")})

	status, err := merge.Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.Equal(t, "merged", status.MergeRequest.State)
}

func TestMergeDoesNotTellTheObserverWhenTheMergeFails(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergeErr = errors.New("conflict")
	observer := &fakeMergedObserver{}
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(observer)

	_, err := merge.Execute(context.Background(), taskID, false, false)

	require.Error(t, err)
	require.NoError(t, merge.WaitNotifications(context.Background()))
	require.Empty(t, observer.merges)
}

// ctxObserver records whether the context it received was already cancelled and whether it carried a deadline.
type ctxObserver struct {
	cancelled   bool
	hasDeadline bool
}

func (o *ctxObserver) MergeRequestMerged(ctx context.Context, _ string, _ models.HostingProvider, _ string, _ models.MergeRequest) error {
	o.cancelled = ctx.Err() != nil
	_, o.hasDeadline = ctx.Deadline()
	return nil
}

func TestMergeTellsTheObserverEvenWhenTheRequestContextIsCancelledAndBoundsItsTime(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergedMR = mergeRequest(7, "merged")
	observer := &ctxObserver{}
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(observer)
	ctx, cancel := context.WithCancel(context.Background())
	f.client.onMerge = cancel // the user closes the page right after the provider merged

	_, err := merge.Execute(ctx, taskID, false, false)

	require.NoError(t, err)
	require.NoError(t, merge.WaitNotifications(context.Background()))
	require.False(t, observer.cancelled, "a cancelled request must not lose the notification")
	require.True(t, observer.hasDeadline, "a slow observer must not hold the answer for ever")
}

func TestMergePassesTheSquashChoiceToTheProvider(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open

	_, err := application.NewMergeTaskMergeRequest(f.resolver(), f.remote).Execute(context.Background(), taskID, false, true)

	require.NoError(t, err)
	require.Equal(t, []bool{true}, f.client.squashed)
}

// blockingObserver holds the notification until released, like a Jira that does not answer.
type blockingObserver struct {
	started chan struct{}
	release chan struct{}
	done    chan struct{}
}

func (o *blockingObserver) MergeRequestMerged(context.Context, string, models.HostingProvider, string, models.MergeRequest) error {
	close(o.started)
	<-o.release
	close(o.done)
	return nil
}

func TestMergeAnswersWithoutWaitingForASlowObserverAndShutdownJoinsIt(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergedMR = mergeRequest(7, "merged")
	observer := &blockingObserver{started: make(chan struct{}), release: make(chan struct{}), done: make(chan struct{})}
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(observer)

	status, err := merge.Execute(context.Background(), taskID, false, false)

	require.NoError(t, err, "the merge answers while the observer is still blocked")
	require.Equal(t, "merged", status.MergeRequest.State)
	<-observer.started

	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	require.Error(t, merge.WaitNotifications(short), "a notification still running outlives a short wait")

	close(observer.release)
	require.NoError(t, merge.WaitNotifications(context.Background()))
	<-observer.done
}

type panickingObserver struct{}

func (panickingObserver) MergeRequestMerged(context.Context, string, models.HostingProvider, string, models.MergeRequest) error {
	panic("boom")
}

func TestMergeSurvivesAPanickingObserver(t *testing.T) {
	f := newFixture(t)
	open := mergeRequest(7, "opened")
	f.client.findResult = &open
	f.client.mergedMR = mergeRequest(7, "merged")
	merge := application.NewMergeTaskMergeRequest(f.resolver(), f.remote)
	merge.SetMergedObserver(panickingObserver{})

	_, err := merge.Execute(context.Background(), taskID, false, false)

	require.NoError(t, err)
	require.NoError(t, merge.WaitNotifications(context.Background()))
}
