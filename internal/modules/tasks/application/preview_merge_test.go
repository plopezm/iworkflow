package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

func TestPreviewMergeSaysWhetherTheMergeOnlyCleansUp(t *testing.T) {
	cases := []struct {
		name    string
		status  models.TaskStatus
		remote  *fakeRemote
		want    application.MergePreviewResult
		wantErr bool
	}{
		{name: "already merged on the provider", status: models.StatusAwaitingReview, remote: &fakeRemote{outcome: outbound.RemoteAlreadyMerged}, want: application.MergePreviewResult{CleanupOnly: true}},
		{name: "request that lacks commits of the branch", status: models.StatusAwaitingReview, remote: &fakeRemote{outcome: outbound.RemoteBranchDiffers}, want: application.MergePreviewResult{CleanupOnly: true, BranchDiffers: true}},
		{name: "open request is merged remotely", status: models.StatusAwaitingReview, remote: &fakeRemote{outcome: outbound.RemoteMerged}},
		{name: "no request merges locally", status: models.StatusAwaitingReview, remote: &fakeRemote{outcome: outbound.RemoteNoOpenRequest}},
		{name: "task that cannot merge", status: models.StatusBacklog, remote: &fakeRemote{outcome: outbound.RemoteAlreadyMerged}},
		{name: "provider failure", status: models.StatusAwaitingReview, remote: &fakeRemote{err: errors.New("boom")}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task, repo, _ := mergeFixture(tc.status)
			lifecycle, _ := newLifecycle(repo)

			got, err := application.NewPreviewMerge(lifecycle, tc.remote).Execute(context.Background(), task.ID)

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
			assert.Empty(t, tc.remote.asked, "the preview never merges")
		})
	}
}

func TestPreviewMergeWithoutProviderKeepsTheMergeLabel(t *testing.T) {
	task, repo, _ := mergeFixture(models.StatusAwaitingReview)
	lifecycle, _ := newLifecycle(repo)

	got, err := application.NewPreviewMerge(lifecycle, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, application.MergePreviewResult{}, got)
}

// A multi-project task only cleans up when every repository still to integrate has a request on the provider: one
// without it still needs its local merge. A repository whose request differs from the branch marks the preview.
func TestPreviewMergeOfAMultiProjectTaskAggregatesTheRepositories(t *testing.T) {
	cases := []struct {
		name     string
		outcomes map[string]outbound.RemoteMergeOutcome
		merged   []string
		want     application.MergePreviewResult
	}{
		{name: "every repository has a request", outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteAlreadyMerged, "ws-api": outbound.RemoteAlreadyMerged, "ws-web": outbound.RemoteAlreadyMerged}, want: application.MergePreviewResult{CleanupOnly: true}},
		{name: "one repository still needs a local merge", outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteAlreadyMerged, "ws-api": outbound.RemoteAlreadyMerged}},
		{name: "an open request is merged remotely, not a cleanup", outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteMerged, "ws-api": outbound.RemoteAlreadyMerged, "ws-web": outbound.RemoteAlreadyMerged}},
		{name: "one request lacks commits of its branch", outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteAlreadyMerged, "ws-api": outbound.RemoteBranchDiffers, "ws-web": outbound.RemoteAlreadyMerged}, want: application.MergePreviewResult{CleanupOnly: true, BranchDiffers: true}},
		{name: "extra repositories already merged are not asked", outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteAlreadyMerged}, merged: []string{"ws-api", "ws-web"}, want: application.MergePreviewResult{CleanupOnly: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task, repo, projects, _ := containerMergeFixture(t)
			stored := projects.stored[task.ID.String()]
			for index := range stored {
				for _, workspaceID := range tc.merged {
					if stored[index].WorkspaceID == workspaceID {
						stored[index].Merged = true
					}
				}
			}
			remote := &remoteByWorkspace{outcomes: tc.outcomes}

			got, err := application.NewPreviewMerge(multiProjectLifecycle(repo, projects), remote).Execute(context.Background(), task.ID)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			if len(tc.merged) > 0 {
				assert.Equal(t, []string{task.ID.String() + "/" + ownWorkspace}, remote.asked)
			}
		})
	}
}

func TestPreviewMergeOfAMultiProjectTaskReportsAProviderFailure(t *testing.T) {
	task, repo, projects, _ := containerMergeFixture(t)
	remote := &remoteByWorkspace{errs: map[string]error{"ws-api": errors.New("boom")}}

	got, err := application.NewPreviewMerge(multiProjectLifecycle(repo, projects), remote).Execute(context.Background(), task.ID)

	require.Error(t, err)
	assert.Equal(t, application.MergePreviewResult{}, got)
}
