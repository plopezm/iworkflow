package di_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// newModuleOn is the bots module over handle, the database of the app: a second module on the same database is the app started again.
func newModuleOn(ctx context.Context, t *testing.T, handle *sql.DB, dataDir string) *di.Module {
	t.Helper()
	module, err := di.NewModule(handle, dataDir, nil, di.WithFolderBrowser((&recordingFolders{}).browser()), di.WithLifetime(ctx)) //nolint:contextcheck // the module takes its context through WithLifetime
	require.NoError(t, err)
	return module
}

// createLocalProvider saves the one provider the resume tests use and returns its id.
func createLocalProvider(ctx context.Context, t *testing.T, module *di.Module) string {
	t.Helper()
	_, err := module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: "http://127.0.0.1:1", Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	return providers[0].ID()
}

// pendingRows counts the knowledge ingests the database still keeps pending.
func pendingRows(t *testing.T, handle *sql.DB) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM bot_knowledge_jobs`).Scan(&count))
	return count
}

// leavePending writes the row an interrupted ingest leaves: the source of the bot had started and did not finish.
func leavePending(ctx context.Context, t *testing.T, handle *sql.DB, botID string, path string) {
	t.Helper()
	_, err := handle.ExecContext(ctx, `INSERT INTO bot_knowledge_jobs (bot_id, locator, path) VALUES (?, ?, ?)`, botID, path, path)
	require.NoError(t, err)
}

// startAgain runs the app's background work of module until the test ends, as the app does at start. The test's end stops the
// work first and waits for it, then closes the ingests.
func startAgain(ctx context.Context, t *testing.T, module *di.Module) {
	t.Helper()
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- module.Run(runCtx) }()
	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-done)
		module.CloseKnowledge()
	})
}

// A source whose ingest the app stopped is resumed when the app starts again: the file becomes a source, and no row stays pending.
func TestAPendingIngestIsResumedWhenTheAppStartsAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	file := writeKnowledgeFile(t, workdir, "notes.md", "alpha beta gamma")
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	handle := dbtest.New(t)
	first := newModuleOn(ctx, t, handle, dataDir)
	bot, err := first.CreateBot.Execute(ctx, botSpecIn(createLocalProvider(ctx, t, first), workdir))
	require.NoError(t, err)
	leavePending(ctx, t, handle, bot.ID(), file)

	// The app is read as it is started again: its own module shows the sources it holds.
	restarted := newModuleOn(ctx, t, handle, dataDir)
	startAgain(ctx, t, restarted)

	require.Eventually(t, func() bool {
		sources, err := restarted.ListKnowledge.Execute(ctx, bot.ID())
		return err == nil && len(sources) == 1 && pendingRows(t, handle) == 0
	}, 10*time.Second, 10*time.Millisecond, "the file is ingested when the app starts again, and its row is gone")
}

// A source the bot may no longer read is refused when the app starts again: it is never added, and no row stays pending.
func TestAPendingIngestOutsideTheBotIsRefusedWhenTheAppStartsAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	require.NoError(t, os.MkdirAll(workdir, 0o755))
	outside := writeKnowledgeFile(t, filepath.Join(base, "otro"), "secreto.md", "no")
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	handle := dbtest.New(t)
	first := newModuleOn(ctx, t, handle, dataDir)
	bot, err := first.CreateBot.Execute(ctx, botSpecIn(createLocalProvider(ctx, t, first), workdir))
	require.NoError(t, err)
	leavePending(ctx, t, handle, bot.ID(), outside)

	restarted := newModuleOn(ctx, t, handle, dataDir)
	startAgain(ctx, t, restarted)

	require.Eventually(t, func() bool { return pendingRows(t, handle) == 0 }, 10*time.Second, 10*time.Millisecond, "the refused row is no longer pending")
	sources, err := restarted.ListKnowledge.Execute(ctx, bot.ID())
	require.NoError(t, err)
	assert.Empty(t, sources, "a source outside the bot's directory is never added")
}
