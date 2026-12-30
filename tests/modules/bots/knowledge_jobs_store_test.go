package bots_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// The pending ingests of the knowledge sources are kept in the database: a source is pending once, and a source whose ingest
// ends is removed.
func TestKnowledgeJobStoreKeepsEachPendingSourceOnce(t *testing.T) {
	repo, _, ctx := pinSetup(t)
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, t.TempDir())))
	job := outbound.PendingKnowledgeJob{BotID: "b1", Path: "/work/notes.md", Locator: "/work/notes.md"}

	require.NoError(t, repo.SaveKnowledgeJob(ctx, job))
	require.NoError(t, repo.SaveKnowledgeJob(ctx, job), "saving the same source again changes nothing")

	list, err := repo.ListKnowledgeJobs(ctx)
	require.NoError(t, err)
	assert.Equal(t, []outbound.PendingKnowledgeJob{job}, list)

	require.NoError(t, repo.DeleteKnowledgeJob(ctx, "b1", "/work/notes.md"))
	list, err = repo.ListKnowledgeJobs(ctx)
	require.NoError(t, err)
	assert.Empty(t, list, "a source whose ingest ended is no longer pending")
}

// Removing a bot removes its pending ingests with it, so a restarted app never ingests a source of a bot that is gone.
func TestKnowledgeJobsOfADeletedBotAreRemoved(t *testing.T) {
	repo, _, ctx := pinSetup(t)
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, t.TempDir())))
	require.NoError(t, repo.SaveKnowledgeJob(ctx, outbound.PendingKnowledgeJob{BotID: "b1", Path: "/work/notes.md", Locator: "/work/notes.md"}))

	require.NoError(t, repo.DeleteBot(ctx, "b1"))

	list, err := repo.ListKnowledgeJobs(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}
