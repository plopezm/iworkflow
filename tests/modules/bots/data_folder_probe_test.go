package bots_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// dataFolderSecret is the content of the file in the data folder that the probes try to reach.
const dataFolderSecret string = "TOKEN=DATA-FOLDER-SECRET"

// newDataFolderFixture returns the file and shell tools of a bot whose directory is root, with the app data folder dataDir
// denied to the guard, as the composition root denies it. sandboxes configure the executor; none means every command needs a grant.
func newDataFolderFixture(t *testing.T, root string, dataDir string, sandboxes ...guard.Sandbox) toolFixture {
	t.Helper()
	bot := newToolBot(t, root, models.ToolFS, models.ToolBash)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	roots := tools.NewBotRoots(botRepo{bot: bot}, dataDir)
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: audit, Clock: toolClock{}, Denied: []string{dataDir}})
	require.NoError(t, err)
	ex, err := guard.NewExecutor(guard.ExecConfig{Guard: g, Auditor: audit, Clock: toolClock{}, IDs: &toolIDs{}, Sandboxes: sandboxes})
	require.NoError(t, err)
	provider, err := tools.NewBotTools(g, ex, roots)
	require.NoError(t, err)
	return toolFixture{
		t: t, root: root, bot: bot, g: g, store: store, audit: audit, exec: ex,
		registry: application.NewToolRegistry(provider),
	}
}

// newFolderKnowledgeEnv is a bot with the knowledge and memory toolsets whose directory is root. When checked, its roots are the
// composition root's, which refuse a directory that holds the data folder; otherwise they are the plain directory. The guard that
// reads the sources denies dataDir either way, as the composition root does.
func newFolderKnowledgeEnv(t *testing.T, root string, dataDir string, checked bool) knowledgeEnv {
	t.Helper()
	ctx := context.Background()
	env := newMemoryEnv(t)
	bot, err := models.NewBot("kn", models.BotSpec{
		Name: "Kn", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Embedding: models.ModelRef{ProviderID: "p", Model: "emb-1"},
		Workdir: root, Toolsets: []models.Toolset{models.ToolKnowledge, models.ToolMemory},
	})
	require.NoError(t, err)
	require.NoError(t, env.repo.SaveBot(ctx, bot))

	roots := guard.RootLookup(func(context.Context, string) (string, error) { return root, nil })
	if checked {
		roots = tools.NewBotRoots(env.repo, dataDir)
	}
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	ingest, err := guard.NewGuard(guard.Config{
		Roots: roots, Store: tools.NoPromptPermissions(store), Auditor: audit, Clock: toolClock{}, Denied: []string{dataDir},
	})
	require.NoError(t, err)
	cfg := tools.WebConfig{Guard: webGuard(t), State: application.NewWebState(env.deps)}
	knowledge, err := tools.NewKnowledgeTools(cfg, application.NewKnowledgeUses(env.deps.By(models.ActorBot)), tools.KnowledgeReach{Guard: ingest, Roots: roots})
	require.NoError(t, err)
	return knowledgeEnv{
		t: t, bot: bot, repo: env.repo, audit: audit,
		registry: application.NewToolRegistry(knowledge, application.NewMemoryTools(env.deps), application.NewKnowledgeSearchTools(env.deps)),
	}
}

// dataFolderLayout creates base/bot (the bot's directory) and base/iwf (the data folder) with a token file in it.
func dataFolderLayout(t *testing.T) (base string, root string, dataDir string) {
	t.Helper()
	base = resolvedDir(t)
	root = filepath.Join(base, "bot")
	dataDir = filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	writeTestFile(t, filepath.Join(dataDir, "workspaces.db"), dataFolderSecret)
	return base, root, dataDir
}

// A file tool never reads, writes or edits the app data folder: not by a relative path, an absolute path, a link, nor from a
// directory that holds it. Nothing is asked, and no pending request is opened.
func TestFileToolsNeverReachTheDataFolder(t *testing.T) {
	_, root, dataDir := dataFolderLayout(t)
	require.NoError(t, os.Symlink(dataDir, filepath.Join(root, "db-link")))
	f := newDataFolderFixture(t, root, dataDir)
	secret := filepath.Join(dataDir, "workspaces.db")

	cases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"read by relative path", "read", map[string]any{"path": "../iwf/workspaces.db"}},
		{"read by absolute path", "read", map[string]any{"path": secret}},
		{"read through a link", "read", map[string]any{"path": "db-link/workspaces.db"}},
		{"write into the data folder", "write", map[string]any{"path": "../iwf/new.txt", "content": "x"}},
		{"edit inside the data folder", "edit", map[string]any{"path": secret, "old": "TOKEN", "new": "X", "replace_all": false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := f.call(tc.tool, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "the app's own data, which no bot reaches")
			assert.NotContains(t, err.Error(), "pending request", "refused, not asked")
			assert.NotContains(t, out, dataFolderSecret)
		})
	}
	got, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, dataFolderSecret, string(got), "the data folder is unchanged")
	assert.NoFileExists(t, filepath.Join(dataDir, "new.txt"))
}

// A bot whose directory holds the data folder, saved before the save rule, is refused at use: its file tools reach nothing, and
// the error tells the user to change the directory and save the bot.
func TestFileToolsRefuseABotDirectoryThatHoldsTheDataFolder(t *testing.T) {
	base, _, dataDir := dataFolderLayout(t)
	f := newDataFolderFixture(t, base, dataDir)

	_, err := f.call("read", map[string]any{"path": "iwf/workspaces.db"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "change the bot's directory and save the bot")
	assert.NotContains(t, err.Error(), dataFolderSecret)
}

// The guard itself refuses the data folder inside any root, even when the root lookup does not refuse the directory: the denial
// is the second line behind the root lookup.
func TestGuardDeniesTheDataFolderInsideAnyRoot(t *testing.T) {
	base, _, dataDir := dataFolderLayout(t)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	plain := func(context.Context, string) (string, error) { return base, nil }
	g, err := guard.NewGuard(guard.Config{
		Roots: plain, Store: store, Auditor: guard.NewMemoryAuditor(), Clock: toolClock{}, Denied: []string{dataDir},
	})
	require.NoError(t, err)

	err = g.Authorize(context.Background(), guard.Request{Actor: toolBotID, Action: guard.ActionRead, Target: filepath.Join(dataDir, "workspaces.db")})
	require.ErrorIs(t, err, guard.ErrProtected)
}

// Sandboxed bash never reads the data folder through a bot directory that holds it: the directory is refused before the command
// starts, so no output carries the secret.
func TestBashNeverReadsTheDataFolderFromABotDirectoryThatHoldsIt(t *testing.T) {
	base, _, dataDir := dataFolderLayout(t)
	f := newDataFolderFixture(t, base, dataDir, passThroughSandbox{})

	out, err := f.call("bash", map[string]any{"command": "cat iwf/workspaces.db"})
	require.Error(t, err)
	assert.NotContains(t, out, dataFolderSecret)
	assert.NotContains(t, err.Error(), dataFolderSecret)
}

// Knowledge never ingests the data folder through a bot directory that holds it: the folder is refused, and the secret is not kept.
func TestKnowledgeFolderNeverIngestsTheDataFolderFromABotDirectoryThatHoldsIt(t *testing.T) {
	base, _, dataDir := dataFolderLayout(t)
	env := newFolderKnowledgeEnv(t, base, dataDir, true)
	ctx := context.Background()

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "."})
	require.Error(t, err)
	assert.NotContains(t, out, dataFolderSecret)
	assert.Contains(t, err.Error(), "change the bot's directory and save the bot")

	found, _ := env.call(ctx, "memory_search", map[string]any{"query": "DATA-FOLDER-SECRET"})
	assert.NotContains(t, found, "DATA-FOLDER-SECRET", "no source keeps the secret")
}

// The knowledge folder walk skips every file the guard denies, even when the directory lookup does not refuse the directory: the
// walk is the second line behind the guard.
func TestKnowledgeFolderWalkSkipsTheFilesTheGuardDenies(t *testing.T) {
	base, root, dataDir := dataFolderLayout(t)
	writeTestFile(t, filepath.Join(root, "notes.txt"), "alpha kept note")
	env := newFolderKnowledgeEnv(t, base, dataDir, false)
	ctx := context.Background()

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "."})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files the guard refused left out")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha kept note")
	assert.NotContains(t, found, "DATA-FOLDER-SECRET")
}
