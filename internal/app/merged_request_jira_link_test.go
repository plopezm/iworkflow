package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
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

// recordingLinker keeps every link it was asked to add, in order.
type recordingLinker struct {
	links []linkCall
}

type linkCall struct {
	taskID, url, title string
}

func (r *recordingLinker) Execute(_ context.Context, taskID string, url string, title string) (bool, error) {
	r.links = append(r.links, linkCall{taskID: taskID, url: url, title: title})
	return true, nil
}

func mergedRequest() codehostingmodels.MergeRequest {
	return codehostingmodels.MergeRequest{IID: 7, Title: "Fix login", WebURL: "https://git/mr/7"}
}

// multiProjectCheck answers every lookup with the given answer, like the task lookup bound in the composition root.
func multiProjectCheck(multi bool, err error) func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return multi, err }
}

// warnLogger records the warnings of the bridge in the returned buffer.
func warnLogger() (*slog.Logger, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})), logs
}

func TestMergedRequestIsLinkedInJiraWithTheProviderVocabulary(t *testing.T) {
	linker := &fakeTaskLinker{}
	bridge := &mergedRequestJiraLink{inner: linker, multiProject: multiProjectCheck(false, nil), retryPause: time.Nanosecond}

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitLab, "acme/api", mergedRequest()))
	assert.Equal(t, "task-1", linker.taskID)
	assert.Equal(t, "https://git/mr/7", linker.url)
	assert.Equal(t, "MR !7: Fix login", linker.title)

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitHub, "owner/repo", mergedRequest()))
	assert.Equal(t, "PR #7: Fix login", linker.title)
}

func TestSingleProjectTaskKeepsTheTitleWithoutTheProject(t *testing.T) {
	linker := &fakeTaskLinker{}
	bridge := &mergedRequestJiraLink{inner: linker, multiProject: multiProjectCheck(false, nil), retryPause: time.Nanosecond}

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest()))
	assert.Equal(t, "MR !7: Fix login", linker.title)

	noTitle := codehostingmodels.MergeRequest{IID: 7, WebURL: "https://git/mr/7"}
	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", noTitle))
	assert.Equal(t, "MR !7", linker.title)
}

func TestMultiProjectTaskTitleNamesTheProjectOfTheRequest(t *testing.T) {
	cases := []struct {
		name     string
		provider codehostingmodels.HostingProvider
		project  string
		request  codehostingmodels.MergeRequest
		want     string
	}{
		{
			name:     "gitlab with title",
			provider: codehostingmodels.GitLab,
			project:  "acme/api",
			request:  mergedRequest(),
			want:     "MR !7 (acme/api): Fix login",
		},
		{
			name:     "gitlab without title",
			provider: codehostingmodels.GitLab,
			project:  "acme/api",
			request:  codehostingmodels.MergeRequest{IID: 7, WebURL: "https://git/mr/7"},
			want:     "MR !7 (acme/api)",
		},
		{
			name:     "github with title",
			provider: codehostingmodels.GitHub,
			project:  "owner/repo",
			request:  mergedRequest(),
			want:     "PR #7 (owner/repo): Fix login",
		},
		{
			name:     "github without title",
			provider: codehostingmodels.GitHub,
			project:  "owner/repo",
			request:  codehostingmodels.MergeRequest{IID: 7, WebURL: "https://git/mr/7"},
			want:     "PR #7 (owner/repo)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			linker := &fakeTaskLinker{}
			bridge := &mergedRequestJiraLink{inner: linker, multiProject: multiProjectCheck(true, nil), retryPause: time.Nanosecond}

			require.NoError(t, bridge.MergeRequestMerged(context.Background(), "t", tc.provider, tc.project, tc.request))
			assert.Equal(t, tc.want, linker.title)
		})
	}
}

func TestMultiProjectTitleFallsBackToTheSingleProjectFormWhenTheCheckFails(t *testing.T) {
	cases := map[string]func(context.Context, string) (bool, error){
		"check fails":   multiProjectCheck(false, errors.New("task lookup down")),
		"check unbound": nil,
	}
	for name, check := range cases {
		t.Run(name, func(t *testing.T) {
			linker := &fakeTaskLinker{}
			logger, logs := warnLogger()
			bridge := &mergedRequestJiraLink{inner: linker, multiProject: check, logger: logger, retryPause: time.Nanosecond}

			require.NoError(t, bridge.MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest()))
			assert.Equal(t, "MR !7: Fix login", linker.title, "the link is still added, with the title of a single-project task")
			assert.Equal(t, 1, linker.calls)
			assert.Contains(t, logs.String(), "level=WARN", "the fallback is logged as a warning")
		})
	}
}

func TestSeveralMergedRequestsOfOneTaskAreLinkedOneByOne(t *testing.T) {
	linker := &recordingLinker{}
	bridge := &mergedRequestJiraLink{inner: linker, multiProject: multiProjectCheck(true, nil), retryPause: time.Nanosecond}
	api := codehostingmodels.MergeRequest{IID: 7, Title: "Fix login", WebURL: "https://gitlab/acme/api/-/merge_requests/7"}
	web := codehostingmodels.MergeRequest{IID: 7, Title: "Fix login", WebURL: "https://gitlab/acme/web/-/merge_requests/7"}

	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitLab, "acme/api", api))
	require.NoError(t, bridge.MergeRequestMerged(context.Background(), "task-1", codehostingmodels.GitLab, "acme/web", web))

	require.Equal(t, []linkCall{
		{taskID: "task-1", url: "https://gitlab/acme/api/-/merge_requests/7", title: "MR !7 (acme/api): Fix login"},
		{taskID: "task-1", url: "https://gitlab/acme/web/-/merge_requests/7", title: "MR !7 (acme/web): Fix login"},
	}, linker.links, "two requests with the same IID in different projects are two distinct links")
}

func TestMergedRequestLinkIsSkippedWithoutJiraAndReportsRealFailures(t *testing.T) {
	require.NoError(t, (&mergedRequestJiraLink{}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest()))
	require.NoError(t, (&mergedRequestJiraLink{inner: &fakeTaskLinker{err: jiraerrors.NotConfigured()}}).
		MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest()))

	boom := errors.New("jira down")
	err := (&mergedRequestJiraLink{inner: &fakeTaskLinker{err: boom}}).
		MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest())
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

	err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest())

	require.NoError(t, err)
	assert.Equal(t, 3, linker.calls)
}

func TestMergedRequestLinkGivesUpAfterTheAttemptsAndStopsOnACancelledContext(t *testing.T) {
	linker := &flakyLinker{failures: 100}
	err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest())
	require.Error(t, err)
	assert.Equal(t, mergedLinkAttempts, linker.calls)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := &flakyLinker{failures: 100}
	require.Error(t, (&mergedRequestJiraLink{inner: cancelled, retryPause: time.Nanosecond}).MergeRequestMerged(ctx, "t", codehostingmodels.GitLab, "acme/api", mergedRequest()))
	assert.Equal(t, 1, cancelled.calls)
}

func TestMergedRequestLinkIsNotRetriedAfterAPermanentJiraFailure(t *testing.T) {
	for _, permanent := range []error{jiraerrors.Unauthorized(), jiraerrors.IssueNotFound("A-1")} {
		linker := &flakyLinker{failures: 100, permanent: permanent}

		err := (&mergedRequestJiraLink{inner: linker, retryPause: time.Nanosecond}).
			MergeRequestMerged(context.Background(), "t", codehostingmodels.GitLab, "acme/api", mergedRequest())

		require.ErrorIs(t, err, permanent)
		assert.Equal(t, 1, linker.calls, "%v is not transient", permanent)
	}
}
