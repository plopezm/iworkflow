package bots_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

var integrationNow = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

// keywordEmbedder is deterministic: a vector counts how often alpha, beta and gamma appear in the text.
type keywordEmbedder struct{}

func (keywordEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for _, text := range texts {
		lower := strings.ToLower(text)
		out = append(out, []float32{
			float32(strings.Count(lower, "alpha")),
			float32(strings.Count(lower, "beta")),
			float32(strings.Count(lower, "gamma")),
		})
	}
	return out, nil
}

type keywordEmbedders struct{}

func (keywordEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	return keywordEmbedder{}, nil
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }

type sequenceIDs struct{ n int }

func (s *sequenceIDs) NewID() string {
	s.n++
	return "id" + strconv.Itoa(s.n)
}

// memoryEnv is a main database with a provider and two bots with embeddings ("a1", "a2") and one without ("lex"),
// plus the per-bot files under <dir>/bots.
type memoryEnv struct {
	dir    string
	base   string
	main   *sql.DB
	stores *persistence.MemoryStores
	repo   *persistence.Repository
	deps   application.MemoryDeps
}

func newMemoryEnv(t *testing.T) memoryEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	base := filepath.Join(dir, "bots")
	stores, err := persistence.NewMemoryStores(base)
	require.NoError(t, err)
	main := dbtest.New(t)
	repo := persistence.NewRepository(main)

	provider, err := models.NewProvider("p", "Local", models.KindOpenAI, models.CredentialAPIKey, "http://localhost:11434/v1", "")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	chat := models.ModelRef{ProviderID: "p", Model: "chat"}
	embedding := models.ModelRef{ProviderID: "p", Model: "emb-1"}
	for _, id := range []string{"a1", "a2"} {
		bot, err := models.NewBot(id, models.BotSpec{Name: "Bot " + id, Chat: chat, Embedding: embedding, Workdir: "/work/" + id})
		require.NoError(t, err)
		require.NoError(t, repo.SaveBot(ctx, bot))
	}
	lex, err := models.NewBot("lex", models.BotSpec{Name: "Lex", Chat: chat, Workdir: "/work/lex"})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, lex))

	return memoryEnv{
		dir: dir, base: base, main: main, stores: stores, repo: repo,
		deps: application.MemoryDeps{
			Bots: repo, Stores: stores, Embedders: keywordEmbedders{}, Clock: fixedClock{at: integrationNow},
			IDs: &sequenceIDs{}, Chunking: models.ChunkOptions{MaxChars: 200, Overlap: 0},
		},
	}
}

func TestMemoryFileIsCreatedWith0600InA0700Folder(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()

	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)

	file := filepath.Join(env.base, "a1.db")
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "the memory file is private")
	dirInfo, err := os.Stat(env.base)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm(), "the bots folder is private")
}

func TestExistingMemoryFileIsTightenedTo0600(t *testing.T) {
	env := newMemoryEnv(t)
	require.NoError(t, os.MkdirAll(env.base, 0o755))
	file := filepath.Join(env.base, "a1.db")
	require.NoError(t, os.WriteFile(file, nil, 0o644))

	store, err := env.stores.Open(context.Background(), "a1")
	require.NoError(t, err)
	require.NoError(t, store.Close())

	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestMemoryRoundTrip(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()

	saved, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)
	assert.True(t, saved.Embedded)

	list, err := application.NewListMemories(env.deps).Execute(ctx, "a1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "alpha note", list[0].Content())
	assert.Equal(t, integrationNow, list[0].CreatedAt())

	updated, err := application.NewUpdateMemory(env.deps).Execute(ctx, "a1", saved.Memory.ID(), "beta gamma")
	require.NoError(t, err)
	assert.Equal(t, "beta gamma", updated.Memory.Content())

	require.NoError(t, application.NewDeleteMemory(env.deps).Execute(ctx, "a1", saved.Memory.ID()))
	list, err = application.NewListMemories(env.deps).Execute(ctx, "a1")
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.ErrorIs(t, application.NewDeleteMemory(env.deps).Execute(ctx, "a1", saved.Memory.ID()), berrors.ErrMemoryNotFound)
}

func TestLexicalSearchUsesFTS5(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	save := application.NewSaveMemory(env.deps)
	_, err := save.Execute(ctx, "lex", "The invoice for March is paid.")
	require.NoError(t, err)
	_, err = save.Execute(ctx, "lex", "Walking the dog on Sundays.")
	require.NoError(t, err)

	search, err := application.NewSearchMemory(env.deps).Execute(ctx, "lex", "invoice", 5)
	require.NoError(t, err)
	assert.Equal(t, application.SearchLexical, search.Mode)
	require.Len(t, search.Hits, 1)
	assert.Equal(t, "The invoice for March is paid.", search.Hits[0].Text)

	punctuated, err := application.NewSearchMemory(env.deps).Execute(ctx, "lex", `dog" OR "x*-(`, 5)
	require.NoError(t, err, "FTS5 syntax in a user query is quoted, not executed")
	require.Len(t, punctuated.Hits, 1)
	assert.Equal(t, "Walking the dog on Sundays.", punctuated.Hits[0].Text)
}

func TestHybridRankingWithDeterministicEmbedder(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	save := application.NewSaveMemory(env.deps)
	for _, content := range []string{"beta beta beta", "alpha note about invoices", "gamma alpha"} {
		_, err := save.Execute(ctx, "a1", content)
		require.NoError(t, err)
	}

	search, err := application.NewSearchMemory(env.deps).Execute(ctx, "a1", "alpha", 5)
	require.NoError(t, err)
	assert.Equal(t, application.SearchHybrid, search.Mode)
	require.NotEmpty(t, search.Hits)
	assert.Equal(t, "alpha note about invoices", search.Hits[0].Text)
	for _, hit := range search.Hits {
		assert.NotEqual(t, "beta beta beta", hit.Text, "no match in either ranking is not returned")
	}
}

func TestSessionSearchUsesFTSOverBothKinds(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	record := application.NewRecordMessage(env.deps)
	_, err := record.Execute(ctx, "a1", application.MessageInput{Kind: models.SessionChat, Role: models.RoleUser, Content: "factura de marzo"})
	require.NoError(t, err)
	_, err = record.Execute(ctx, "a1", application.MessageInput{Kind: models.SessionCron, Role: models.RoleAssistant, Content: "factura pagada"})
	require.NoError(t, err)

	hits, err := application.NewSearchSessions(env.deps).Execute(ctx, "a1", "marzo", 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, models.SessionChat, hits[0].Kind)
	assert.Equal(t, "factura de marzo", hits[0].Content)
}

func TestDownMigrationRevertsTheMemorySchema(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })

	require.NoError(t, persistence.MigrateMemorySchema(ctx, handle))
	assert.Equal(t, memorySchemaTables, schemaTables(t, handle), "the tables exist after Up")

	require.NoError(t, persistence.RollbackMemorySchema(ctx, handle))
	assert.Empty(t, schemaTables(t, handle), "Down removes every table, FTS included")

	require.NoError(t, persistence.MigrateMemorySchema(ctx, handle), "Up works again after Down")
	assert.Equal(t, memorySchemaTables, schemaTables(t, handle))
}

// memorySchemaTables are the tables of the per-bot file, FTS5 virtual tables included.
var memorySchemaTables = []string{"chunks", "chunks_fts", "memories", "messages", "messages_fts", "sessions"}

// schemaTables lists the per-bot tables that exist in handle.
func schemaTables(t *testing.T, handle *sql.DB) []string {
	t.Helper()
	rows, err := handle.Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('memories', 'chunks', 'chunks_fts', 'sessions', 'messages', 'messages_fts') ORDER BY name")
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var found []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		found = append(found, name)
	}
	require.NoError(t, rows.Err())
	return found
}

func TestDeleteBotRemovesItsMemoryFile(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)
	file := filepath.Join(env.base, "a1.db")
	_, err = os.Stat(file)
	require.NoError(t, err)

	require.NoError(t, application.NewDeleteBot(env.repo, env.stores, nil, nil).Execute(ctx, "a1"))
	_, err = os.Stat(file)
	assert.ErrorIs(t, err, os.ErrNotExist, "deleting the bot deletes its file")
	_, err = env.repo.GetBot(ctx, "a1")
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
	_, err = os.Stat(filepath.Join(env.base, "a2.db"))
	assert.ErrorIs(t, err, os.ErrNotExist, "a bot that never saved a memory has no file to remove")
	require.NoError(t, application.NewDeleteBot(env.repo, env.stores, nil, nil).Execute(ctx, "a2"), "deleting a file that does not exist is not an error")
}

func TestUnsafeBotIDsNeverTouchTheFilesystem(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	outside := filepath.Dir(env.base)
	victim := filepath.Join(outside, "victim.db")
	require.NoError(t, os.WriteFile(victim, []byte("keep me"), 0o600))
	before := names(t, outside)

	ids := []string{
		"../victim", "../x", "a/b", "..", ".", "/abs/path", filepath.Join(outside, "victim"), "", " ", "a\\b",
		"x.db", "bots/../victim", "a\x00b", strings.Repeat("z", 65),
	}
	for _, id := range ids {
		_, err := env.stores.Open(ctx, id)
		assert.ErrorIs(t, err, berrors.ErrInvalidID, "open %q", id)
		assert.ErrorIs(t, env.stores.Delete(ctx, id), berrors.ErrInvalidID, "delete %q", id)
		_, err = application.NewSaveMemory(env.deps).Execute(ctx, id, "alpha")
		assert.ErrorIs(t, err, berrors.ErrBotNotFound, "save for %q", id)
	}

	assert.Equal(t, before, names(t, outside), "nothing was created or removed outside the bots folder")
	content, err := os.ReadFile(victim)
	require.NoError(t, err)
	assert.Equal(t, "keep me", string(content))
	_, err = os.Stat(env.base)
	assert.ErrorIs(t, err, os.ErrNotExist, "rejected ids do not even create the bots folder")
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

func TestSymlinkedMemoryFileIsRefused(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	require.NoError(t, os.MkdirAll(env.base, 0o700))
	secret := filepath.Join(env.dir, "secret.db")
	require.NoError(t, os.WriteFile(secret, []byte("secret"), 0o600))
	require.NoError(t, os.Symlink(secret, filepath.Join(env.base, "a1.db")))

	_, err := env.stores.Open(ctx, "a1")
	assert.Error(t, err, "a link in the bots folder is not followed")
	assert.Error(t, env.stores.Delete(ctx, "a1"))
	content, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "secret", string(content))
}

func TestTwoBotsNeverSeeEachOthersMemories(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha private note")
	require.NoError(t, err)

	list, err := application.NewListMemories(env.deps).Execute(ctx, "a2")
	require.NoError(t, err)
	assert.Empty(t, list)
	search, err := application.NewSearchMemory(env.deps).Execute(ctx, "a2", "alpha", 5)
	require.NoError(t, err)
	assert.Empty(t, search.Hits)
	hits, err := application.NewSearchSessions(env.deps).Execute(ctx, "a2", "private", 5)
	require.NoError(t, err)
	assert.Empty(t, hits)
}

// Ensures the main database is not used by the per-bot store: a bot memory leaves no table in it.
func TestMemoryDoesNotTouchTheMainDatabase(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)
	for _, name := range []string{"memories", "chunks", "sessions", "messages"} {
		var count int
		require.NoError(t, env.main.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = ?", name).Scan(&count))
		assert.Zero(t, count, "table %s belongs to the per-bot file, not to the main database", name)
	}
}

// A deleted memory must stop matching on the real store: its chunks leave FTS5 and the vector ranking, which relies on
// ON DELETE CASCADE with foreign_keys enabled by db.Open. The survivor keeps the test from passing on an empty index.
func TestDeletedMemoryStopsMatchingInFTSAndVectorSearch(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	save := application.NewSaveMemory(env.deps)
	doomed, err := save.Execute(ctx, "a1", "alpha invoice")
	require.NoError(t, err)
	_, err = save.Execute(ctx, "a1", "alpha survivor")
	require.NoError(t, err)

	search := application.NewSearchMemory(env.deps)
	before, err := search.Execute(ctx, "a1", "alpha", 5)
	require.NoError(t, err)
	require.Len(t, before.Hits, 2)

	require.NoError(t, application.NewDeleteMemory(env.deps).Execute(ctx, "a1", doomed.Memory.ID()))

	after, err := search.Execute(ctx, "a1", "alpha", 5)
	require.NoError(t, err)
	require.Len(t, after.Hits, 1, "the deleted chunk leaves both the FTS5 and the vector ranking")
	assert.Equal(t, "alpha survivor", after.Hits[0].Text)

	lexical, err := search.Execute(ctx, "a1", "invoice", 5)
	require.NoError(t, err)
	assert.Empty(t, lexical.Hits, "the words of the deleted memory match nothing")
}

// After an update, the old wording matches nothing and the new wording matches the replaced chunks.
func TestUpdatedMemoryMatchesOnlyItsNewText(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	saved, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha old wording")
	require.NoError(t, err)
	updated, err := application.NewUpdateMemory(env.deps).Execute(ctx, "a1", saved.Memory.ID(), "beta new wording")
	require.NoError(t, err)

	search := application.NewSearchMemory(env.deps)
	for _, word := range []string{"alpha", "old"} {
		stale, err := search.Execute(ctx, "a1", word, 5)
		require.NoError(t, err)
		assert.Empty(t, stale.Hits, "the replaced wording %q no longer matches", word)
	}
	fresh, err := search.Execute(ctx, "a1", "beta", 5)
	require.NoError(t, err)
	require.Len(t, fresh.Hits, 1)
	assert.Equal(t, updated.Memory.Content(), fresh.Hits[0].Text)
}

// Several callers opening the same new bot at once must all succeed and leave one fully migrated file.
func TestConcurrentFirstOpensOfANewBotAllSucceed(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	const callers = 16
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			store, err := env.stores.Open(ctx, "a1")
			if err != nil {
				errs[i] = err
				return
			}
			errs[i] = store.Close()
		}()
	}
	wg.Wait()
	require.NoError(t, errors.Join(errs...), "every first open of the same bot succeeds")

	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha after the race")
	require.NoError(t, err, "the schema is complete after the race")
	info, err := os.Stat(filepath.Join(env.base, "a1.db"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// Later opens of the same bot in one process skip the folder setup, so a change made since the first open is kept.
func TestLaterOpensOfABotSkipTheFolderSetup(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	store, err := env.stores.Open(ctx, "a1")
	require.NoError(t, err)
	require.NoError(t, store.Close())

	require.NoError(t, os.Chmod(env.base, 0o755))
	store, err = env.stores.Open(ctx, "a1")
	require.NoError(t, err)
	require.NoError(t, store.Close())

	info, err := os.Stat(env.base)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm(), "the folder is protected on the first open only")
}

// A file that was deleted, or removed outside the store, is created again and migrated, never left without a schema.
func TestOpenMigratesAgainAfterTheFileWasDeletedOrRemoved(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	file := filepath.Join(env.base, "a1.db")

	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)
	require.NoError(t, env.stores.Delete(ctx, "a1"))
	_, err = application.NewSaveMemory(env.deps).Execute(ctx, "a1", "beta note")
	require.NoError(t, err, "a re-created file gets its schema again")

	require.NoError(t, os.Remove(file))
	_, err = application.NewSaveMemory(env.deps).Execute(ctx, "a1", "gamma note")
	require.NoError(t, err, "a file removed outside the store is created again")
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	list, err := application.NewListMemories(env.deps).Execute(ctx, "a1")
	require.NoError(t, err)
	require.Len(t, list, 1, "the new file holds only what was saved after it")
	assert.Equal(t, "gamma note", list[0].Content())
}

// The per-bot handle waits for a writer holding the file instead of failing at once: db.Open sets busy_timeout(5000)
// and the per-bot file is opened with it.
func TestBotFileWaitsForALockedWriterInsteadOfFailing(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha note")
	require.NoError(t, err)

	other, err := db.Open(ctx, filepath.Join(env.base, "a1.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() })
	conn, err := other.Conn(ctx)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE")
	require.NoError(t, err)

	var release errgroup.Group
	release.Go(func() error {
		time.Sleep(300 * time.Millisecond)
		_, err := conn.ExecContext(ctx, "COMMIT")
		return err
	})
	_, saveErr := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "beta note")
	releaseErr := release.Wait()
	require.NoError(t, conn.Close())
	require.NoError(t, releaseErr)
	require.NoError(t, saveErr, "the write waits for the lock instead of failing with database is locked")

	list, err := application.NewListMemories(env.deps).Execute(ctx, "a1")
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

// Delete refuses a symbolic link in place of a side file, and the file it points to outside the folder survives.
func TestDeleteRefusesASymlinkedWALFileAndLeavesItsTarget(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	require.NoError(t, os.MkdirAll(env.base, 0o700))
	target := filepath.Join(env.dir, "outside.wal")
	require.NoError(t, os.WriteFile(target, []byte("outside"), 0o600))
	link := filepath.Join(env.base, "a1.db-wal")
	require.NoError(t, os.Symlink(target, link))

	err := env.stores.Delete(ctx, "a1")
	assert.ErrorIs(t, err, berrors.ErrMemoryStorage, "a symbolic link side file is refused")
	content, readErr := os.ReadFile(target)
	require.NoError(t, readErr)
	assert.Equal(t, "outside", string(content), "the target outside the bots folder survives")
	_, lstatErr := os.Lstat(link)
	assert.NoError(t, lstatErr, "the link is not removed either")
}

// Delete refuses a directory named like the memory file and leaves it, and what it holds, intact.
func TestDeleteRefusesADirectoryNamedAsTheBotFile(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	dir := filepath.Join(env.base, "a1.db")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	marker := filepath.Join(dir, "keep.txt")
	require.NoError(t, os.WriteFile(marker, []byte("keep"), 0o600))

	err := env.stores.Delete(ctx, "a1")
	assert.ErrorIs(t, err, berrors.ErrMemoryStorage, "a directory is not removed")
	info, statErr := os.Lstat(dir)
	require.NoError(t, statErr)
	assert.True(t, info.IsDir(), "the directory is still there")
	content, readErr := os.ReadFile(marker)
	require.NoError(t, readErr)
	assert.Equal(t, "keep", string(content))
}

// On the real store: after the bot switches embeddings models, its chunks of the old model are counted as stale and
// are not ranked by vector; a chunk of the new model ranks.
func TestSearchCountsChunksOfAnotherEmbeddingsModelOnTheRealStore(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	_, err := application.NewSaveMemory(env.deps).Execute(ctx, "a1", "alpha first")
	require.NoError(t, err)

	chat := models.ModelRef{ProviderID: "p", Model: "chat"}
	next := models.ModelRef{ProviderID: "p", Model: "emb-2"}
	_, err = application.NewUpdateBot(env.repo, env.repo, openBotFolders{}).Execute(ctx, "a1", models.BotSpec{Name: "Bot a1", Chat: chat, Embedding: next, Workdir: "/work/a1"})
	require.NoError(t, err)

	search, err := application.NewSearchMemory(env.deps).Execute(ctx, "a1", "alpha", 5)
	require.NoError(t, err)
	assert.Equal(t, 1, search.StaleChunks)
	assert.Equal(t, application.SearchLexical, search.Mode)
	require.Len(t, search.Hits, 1)
	assert.Equal(t, "alpha first", search.Hits[0].Text)

	_, err = application.NewSaveMemory(env.deps).Execute(ctx, "a1", "beta second")
	require.NoError(t, err)
	search, err = application.NewSearchMemory(env.deps).Execute(ctx, "a1", "beta", 5)
	require.NoError(t, err)
	assert.Equal(t, 1, search.StaleChunks)
	assert.Equal(t, application.SearchHybrid, search.Mode)
	require.NotEmpty(t, search.Hits)
	assert.Equal(t, "beta second", search.Hits[0].Text)
}
