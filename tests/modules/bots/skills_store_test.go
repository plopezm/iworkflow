package bots_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

const storeSkillSchema = `{"type":"object","properties":{"city":{"type":"string","maxLength":40}},"required":["city"]}`

// openBotFile opens the per-bot file of botID under a fresh bots folder and closes it when the test ends.
func openBotFile(t *testing.T, stores *persistence.MemoryStores, botID string) outbound.MemoryStore {
	t.Helper()
	store, err := stores.Open(context.Background(), botID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func newStoreSkill(t *testing.T, name string, at time.Time) models.Skill {
	t.Helper()
	skill, err := models.NewSkill(models.SkillSpec{
		Name: name, Description: "Looks up " + name, Kind: models.SkillScript,
		Command: []string{"python3", "scripts/" + name + ".py"}, InputSchema: storeSkillSchema, Timeout: 90 * time.Second,
	}, at)
	require.NoError(t, err)
	return skill
}

func TestSkillsRoundTripThroughTheBotFile(t *testing.T) {
	ctx := context.Background()
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	store := openBotFile(t, stores, "bot1")

	script := newStoreSkill(t, "weather", integrationNow)
	markdown, err := models.NewSkill(models.SkillSpec{Name: "greet", Description: "Greets", Kind: models.SkillMarkdown, Instructions: "# Hi\n\nSay hello."}, integrationNow.Add(time.Minute))
	require.NoError(t, err)
	require.NoError(t, store.CreateSkill(ctx, script))
	require.NoError(t, store.CreateSkill(ctx, markdown))

	gotScript, err := store.GetSkill(ctx, "weather")
	require.NoError(t, err)
	assert.Equal(t, script, gotScript, "every field survives the round trip, including the timestamp and the timeout")
	assert.Equal(t, 90*time.Second, gotScript.Timeout())
	assert.Equal(t, []string{"python3", "scripts/weather.py"}, gotScript.Command())

	gotMarkdown, err := store.GetSkill(ctx, "greet")
	require.NoError(t, err)
	assert.Equal(t, markdown, gotMarkdown)

	list, _, err := store.ListSkills(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "greet", list[0].Name(), "the list is ordered by name")
	assert.Equal(t, "weather", list[1].Name())
}

func TestSkillCreateRefusesADuplicateNameAndReplaceNeedsAnExistingOne(t *testing.T) {
	ctx := context.Background()
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	store := openBotFile(t, stores, "bot1")
	first := newStoreSkill(t, "weather", integrationNow)
	require.NoError(t, store.CreateSkill(ctx, first))

	assert.ErrorIs(t, store.CreateSkill(ctx, newStoreSkill(t, "weather", integrationNow.Add(time.Hour))), berrors.ErrSkillExists)
	got, err := store.GetSkill(ctx, "weather")
	require.NoError(t, err)
	assert.Equal(t, first, got, "the refused create changes nothing")

	later := newStoreSkill(t, "weather", integrationNow.Add(time.Hour))
	require.NoError(t, store.ReplaceSkill(ctx, later))
	got, err = store.GetSkill(ctx, "weather")
	require.NoError(t, err)
	assert.Equal(t, later.UpdatedAt(), got.UpdatedAt())

	assert.ErrorIs(t, store.ReplaceSkill(ctx, newStoreSkill(t, "ghost", integrationNow)), berrors.ErrSkillNotFound)
}

func TestSkillDeleteAndMissingLookups(t *testing.T) {
	ctx := context.Background()
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	store := openBotFile(t, stores, "bot1")
	require.NoError(t, store.CreateSkill(ctx, newStoreSkill(t, "weather", integrationNow)))

	require.NoError(t, store.DeleteSkill(ctx, "weather"))
	_, err = store.GetSkill(ctx, "weather")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)
	assert.ErrorIs(t, store.DeleteSkill(ctx, "weather"), berrors.ErrSkillNotFound)
	list, _, err := store.ListSkills(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestSkillsOfOneBotAreInvisibleToAnotherBot(t *testing.T) {
	ctx := context.Background()
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	owner := openBotFile(t, stores, "owner")
	other := openBotFile(t, stores, "other")
	require.NoError(t, owner.CreateSkill(ctx, newStoreSkill(t, "private", integrationNow)))

	_, err = other.GetSkill(ctx, "private")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)
	list, _, err := other.ListSkills(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.ErrorIs(t, other.DeleteSkill(ctx, "private"), berrors.ErrSkillNotFound)
	_, err = owner.GetSkill(ctx, "private")
	require.NoError(t, err, "the other bot cannot delete the owner's skill")
}

func TestSkillsSurviveReopeningTheFileAndKeepTheMemoryAlive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	store, err := stores.Open(ctx, "bot1")
	require.NoError(t, err)
	require.NoError(t, store.CreateSkill(ctx, newStoreSkill(t, "weather", integrationNow)))
	memory, err := models.NewMemory("m1", "alpha fact", integrationNow)
	require.NoError(t, err)
	require.NoError(t, store.CreateMemory(ctx, memory, nil))
	require.NoError(t, store.Close())

	reopened, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	again := openBotFile(t, reopened, "bot1")
	_, err = again.GetSkill(ctx, "weather")
	require.NoError(t, err)
	memories, err := again.ListMemories(ctx)
	require.NoError(t, err)
	require.Len(t, memories, 1, "the memory in the same file is still there after reopening")
}

// memoryMigrationsDir is where the per-bot migrations live, relative to this package.
const memoryMigrationsDir string = "../../../internal/modules/bots/infrastructure/adapters/outbound/persistence/memory_migrations"

func TestSkillsMigrationIsAdditiveForABotFileMadeBeforeIt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "old.db")

	// A file as the previous release left it: only the memory and sessions migrations are applied.
	handle, err := db.Open(ctx, file)
	require.NoError(t, err)
	fsys := fstest.MapFS{}
	for _, name := range []string{"20261220110000_create_memory.sql", "20261220110100_create_sessions.sql"} {
		data, readErr := os.ReadFile(filepath.Join(memoryMigrationsDir, name))
		require.NoError(t, readErr)
		fsys[name] = &fstest.MapFile{Data: data}
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, fsys)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `INSERT INTO memories (id, content, created_at, updated_at) VALUES ('m1', 'old fact', ?, ?)`,
		"2026-12-20T10:00:00.000000000Z", "2026-12-20T10:00:00.000000000Z")
	require.NoError(t, err)
	require.NoError(t, handle.Close())

	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	store := openBotFile(t, stores, "old")
	require.NoError(t, store.CreateSkill(ctx, newStoreSkill(t, "weather", integrationNow)))
	memories, err := store.ListMemories(ctx)
	require.NoError(t, err)
	require.Len(t, memories, 1, "the memory written before the upgrade is kept")
	assert.Equal(t, "old fact", memories[0].Content())
}
