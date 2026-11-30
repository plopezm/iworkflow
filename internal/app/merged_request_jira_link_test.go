package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
)

type fakeTaskLinker struct {
	taskID, url, title string
	err                error
	calls              int
}

func (f *fakeTaskLinker) Execute(_ context.Context, taskID string, url string, title string) (bool, error) {
	f.calls++
	f.taskID, f.url, f.title = taskID, url, title
	return f.err == nil, f.err
}

func mergedRequest() codehostingmodels.MergeRequest {
	return codehostingmodels.MergeRequest{IID: 7, Title: "Fix login", WebURL: "https://git/mr/7"}
}

func TestMergedRequestIsLinkedInJiraWithTheProviderVocabulary(t *testing.T) {
	linker := &fakeTaskLinker{}
	bridge := &mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitLab, mergedRequest()))
	assert.Equal(t, "task-1", linker.taskID)
	assert.Equal(t, "https://git/mr/7", linker.url)
	assert.Equal(t, "MR !7: Fix login", linker.title)

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitHub, mergedRequest()))
	assert.Equal(t, "PR #7: Fix login", linker.title)
}

func TestMergedRequestLinkIsSkippedWithoutJiraAndReportsRealFailures(t *testing.T) {
	require.NoError(t, (&mergedRequestJiraLink{}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest()))
	require.NoError(t, (&mergedRequestJiraLink{inner: &fakeTaskLinker{err: jiraerrors.NotConfigured()}}).
		MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest()))

	boom := errors.New("jira down")
	err := (&mergedRequestJiraLink{inner: &fakeTaskLinker{err: boom}}).
		MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest())
	require.ErrorIs(t, err, boom)
}

type flakyLinker struct {
	failures  int
	calls     int
	permanent error
}

func (f *flakyLinker) Execute(context.Context, string, string, string) (bool, error) {
	f.calls++
	if f.calls <= f.failures {
		if f.permanent != nil {
			return false, f.permanent
		}
		return false, jiraerrors.Remote("HTTP 503")
	}
	return true, nil
}

func TestMergedRequestLinkIsRetriedAfterATransientJiraFailure(t *testing.T) {
	linker := &flakyLinker{failures: 2}

	err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest())

	require.NoError(t, err)
	assert.Equal(t, 3, linker.calls)
}

func TestMergedRequestLinkGivesUpAfterTheAttemptsAndStopsOnACancelledContext(t *testing.T) {
	linker := &flakyLinker{failures: 100}
	err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest())
	require.Error(t, err)
	assert.Equal(t, mergedLinkAttempts, linker.calls)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := &flakyLinker{failures: 100}
	require.Error(t, (&mergedRequestJiraLink{inner: cancelled, retryPause: time.Nanosecond}).MergeRequestMerged(ctx, "t", codehostingmodels.GitLab, mergedRequest()))
	assert.Equal(t, 1, cancelled.calls)
}

func TestMergedRequestLinkIsNotRetriedAfterAPermanentJiraFailure(t *testing.T) {
	for _, permanent := range []error{jiraerrors.Unauthorized(), jiraerrors.IssueNotFound("A-1")} {
		linker := &flakyLinker{failures: 100, permanent: permanent}

		err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).
			MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, mergedRequest())

		require.ErrorIs(t, err, permanent)
		assert.Equal(t, 1, linker.calls, "%v is not transient", permanent)
	}
}
