package tasks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The detail page of a finished remote task whose result still awaits its copy on the master shows the "pending sync"
// label; once the sync clears the mark the label is gone (S10).
func TestDetailPageShowsThePendingSyncOfAFinishedRemoteTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	task := newTask(t, workspaceID, "remota-revisar", models.StatusAwaitingReview)
	task.NodeID = "node-1"
	insertTask(t, repo, task)
	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))
	module, _ := boardRouter(t, repo)

	pending := renderDetailTab(t, module, i18n.En, task.ID.String())
	assert.Contains(t, pending, "Pending sync")

	require.NoError(t, repo.Tasks.ClearResultPending(bg(), task.ID))
	synced := renderDetailTab(t, module, i18n.En, task.ID.String())
	assert.NotContains(t, synced, "Pending sync")
	assert.Contains(t, synced, "remota-revisar")
}
