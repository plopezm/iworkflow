package tools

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
)

// localFixture is a bot whose directory is root, with the reader of its knowledge sources. Its guard never asks for permission,
// as the knowledge reads never do.
type localFixture struct {
	root    string
	sources application.LocalSources
}

func newLocalFixture(t *testing.T) localFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	store, err := guard.NewMemoryStore(httpWriteClock{}, &httpWriteIDs{})
	require.NoError(t, err)
	lookup := func(context.Context, string) (string, error) { return root, nil }
	g, err := guard.NewGuard(guard.Config{
		Roots: lookup, Store: NoPromptPermissions(store), Auditor: guard.NewMemoryAuditor(), Clock: httpWriteClock{},
	})
	require.NoError(t, err)
	return localFixture{root: root, sources: NewLocalSources(KnowledgeReach{Guard: g, Roots: lookup})}
}

func (f localFixture) write(t *testing.T, rel string, text string) string {
	t.Helper()
	path := filepath.Join(f.root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
	return path
}

func TestLocateNamesAFileAndAFolderByTheirRealPath(t *testing.T) {
	f := newLocalFixture(t)
	file := f.write(t, "notes/todo.md", "buy milk")
	folder := filepath.Dir(file)

	kind, locator, err := f.sources.Locate(context.Background(), "b1", file)
	require.NoError(t, err)
	assert.Equal(t, models.KnowledgeFile, kind)
	assert.Equal(t, file, locator)

	kind, locator, err = f.sources.Locate(context.Background(), "b1", folder)
	require.NoError(t, err)
	assert.Equal(t, models.KnowledgeFolder, kind)
	assert.Equal(t, folder, locator)
}

func TestLocateRefusesAPathOutsideTheBotsDirectory(t *testing.T) {
	f := newLocalFixture(t)
	outside := filepath.Join(t.TempDir(), "secret.md")
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0o644))

	_, _, err := f.sources.Locate(context.Background(), "b1", outside)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be read as knowledge")
	assert.Contains(t, err.Error(), "does not ask for permission")
}

func TestLocateRefusesAProtectedFile(t *testing.T) {
	f := newLocalFixture(t)
	env := f.write(t, ".env", "TOKEN=1")

	_, _, err := f.sources.Locate(context.Background(), "b1", env)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "protected file and is never ingested")
}

func TestReadKeepsTheTextOfAFile(t *testing.T) {
	f := newLocalFixture(t)
	file := f.write(t, "notes/todo.md", "buy milk")

	source, err := f.sources.Read(context.Background(), "b1", models.KnowledgeFile, file)

	require.NoError(t, err)
	assert.Equal(t, "buy milk", source.Text)
	assert.Empty(t, source.Items)
}

func TestReadAFolderLeavesOutTheProtectedFiles(t *testing.T) {
	f := newLocalFixture(t)
	f.write(t, "docs/a.md", "alpha")
	f.write(t, "docs/.env", "TOKEN=1")
	folder := filepath.Join(f.root, "docs")

	source, err := f.sources.Read(context.Background(), "b1", models.KnowledgeFolder, folder)

	require.NoError(t, err)
	require.Len(t, source.Items, 1, "the protected file is never read, as in the bot's tools")
	assert.Equal(t, "a.md", source.Items[0].Name)
	assert.Equal(t, "alpha", source.Items[0].Content)
	assert.NotEmpty(t, source.Notes, "what was left out is said")
}
