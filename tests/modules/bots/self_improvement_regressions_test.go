package bots_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// regressionBotID is the bot of the regression fixtures; its file is <dir>/<id>.db.
const regressionBotID = "self"

// regressionFixture is one bot with its own memory folder, saved in a real SQLite database. The bot file is migrated, so
// tests can insert rows the current code would never write (legacy rows).
type regressionFixture struct {
	t      *testing.T
	dir    string
	deps   application.MemoryDeps
	skills application.SkillDeps
	bot    models.Bot
}

// newRegressionFixture saves the bot with the given embeddings model (none when zero).
func newRegressionFixture(t *testing.T, embedding models.ModelRef) regressionFixture {
	t.Helper()
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p", models.KindOpenAI, "key")))
	bot, err := models.NewBot(regressionBotID, models.BotSpec{
		Name: "Self", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Embedding: embedding,
		Workdir: resolvedDir(t), Toolsets: []models.Toolset{models.ToolMemory, models.ToolSkillManage},
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	dir := t.TempDir()
	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	deps := application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: gatedEmbedders{embedder: instantEmbedder{}}, Clock: toolClock{}, IDs: &toolIDs{},
	}
	f := regressionFixture{
		t: t, dir: dir, deps: deps, skills: application.SkillDeps{Memory: deps, Paths: tools.ScriptPolicy{}}, bot: bot,
	}
	store, err := stores.Open(ctx, regressionBotID)
	require.NoError(t, err)
	require.NoError(t, store.Close())
	return f
}

// insertRaw runs a statement on the bot's file directly, bypassing every domain check.
func (f regressionFixture) insertRaw(statement string, args ...any) {
	f.t.Helper()
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(f.dir, regressionBotID+".db"))
	require.NoError(f.t, err)
	defer func() { require.NoError(f.t, handle.Close()) }()
	_, err = handle.ExecContext(ctx, statement, args...)
	require.NoError(f.t, err)
}

// legacyMemory inserts a memory row whose content is longer than the domain allows: a row the current code cannot write.
func (f regressionFixture) legacyMemory(id string, content string) {
	f.t.Helper()
	f.insertRaw(`INSERT INTO memories (id, content, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		id, content, "2026-01-01T00:00:00.000000000Z", "2026-01-01T00:00:00.000000000Z")
}

// legacySkill inserts a skill row with the given description, bypassing the domain checks.
func (f regressionFixture) legacySkill(name string, description string) {
	f.t.Helper()
	f.insertRaw(`INSERT INTO skills (name, description, kind, instructions, command, input_schema, timeout_seconds, updated_at) VALUES (?, ?, 'markdown', 'i', '[]', '', 0, '2026-01-01T00:00:00.000000000Z')`,
		name, description)
}

// history returns the bot's changes, newest first.
func (f regressionFixture) history() []models.Change {
	f.t.Helper()
	changes, err := application.NewListChanges(f.deps).Execute(context.Background(), regressionBotID, 500)
	require.NoError(f.t, err)
	return changes
}

// TestConcurrentMemoryUpdatesOnOneBotAllSucceed: eight writers update the same memory of one bot, ten rounds each. Each call
// opens the bot's file on its own, as the screens and the tools do, so the writes contend for the file's lock.
func TestConcurrentMemoryUpdatesOnOneBotAllSucceed(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	seed, err := application.NewSaveMemory(f.deps).Execute(ctx, regressionBotID, "start")
	require.NoError(t, err)
	id := seed.Memory.ID()

	const writers, rounds = 8, 10
	var wg sync.WaitGroup
	failures := make(chan error, writers*rounds)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				if _, err := application.NewUpdateMemory(f.deps).Execute(ctx, regressionBotID, id, fmt.Sprintf("writer %d round %d", w, r)); err != nil {
					failures <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Errorf("concurrent update failed: %v", err)
	}
	assert.Len(t, f.history(), 1+writers*rounds, "every successful update is in the history")
}

// gatedEmbedder blocks its first call until release is closed, and reports the call on entered.
type gatedEmbedder struct {
	entered chan struct{}
	release chan struct{}
}

// Embed returns one vector per text, after the gate opens.
func (g *gatedEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	select {
	case g.entered <- struct{}{}:
	default:
	}
	<-g.release
	out := make([][]float32, 0, len(texts))
	for range texts {
		out = append(out, []float32{1, 0, 0})
	}
	return out, nil
}

// gatedEmbedders hands out one gated embedder for any model.
type gatedEmbedders struct{ embedder outbound.Embedder }

// For returns the gated embedder.
func (g gatedEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	return g.embedder, nil
}

// instantEmbedder answers at once with one fixed vector per text.
type instantEmbedder struct{}

// Embed returns the fixed vectors.
func (instantEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for range texts {
		out = append(out, []float32{1, 0, 0})
	}
	return out, nil
}

// TestEmbeddingDoesNotHoldTheWriteLockOfTheBot: a save waiting for its embedding holds no lock on the bot's file, so another
// write to the same bot goes through while it waits.
func TestEmbeddingDoesNotHoldTheWriteLockOfTheBot(t *testing.T) {
	embedding := models.ModelRef{ProviderID: "p", Model: "emb"}
	f := newRegressionFixture(t, embedding)
	ctx := context.Background()
	seed, err := application.NewSaveMemory(f.deps).Execute(ctx, regressionBotID, "alpha fact")
	require.NoError(t, err)

	gate := &gatedEmbedder{entered: make(chan struct{}, 1), release: make(chan struct{})}
	gated := f.deps
	gated.Embedders = gatedEmbedders{embedder: gate}
	saved := make(chan error, 1)
	go func() {
		_, err := application.NewSaveMemory(gated).Execute(ctx, regressionBotID, "beta fact")
		saved <- err
	}()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the save never reached its embedding")
	}

	deleted := make(chan error, 1)
	go func() { deleted <- application.NewDeleteMemory(f.deps).Execute(ctx, regressionBotID, seed.Memory.ID()) }()
	select {
	case err := <-deleted:
		require.NoError(t, err, "a write goes through while another waits for its embedding")
	case <-time.After(5 * time.Second):
		close(gate.release)
		t.Fatal("the delete waited for the embedding: the write lock is held during embedding")
	}
	close(gate.release)
	require.NoError(t, <-saved)
}

// TestLegacySkillNamedMemoryCanBeDeleted: a skill created before "memory" became a reserved name stays deletable.
func TestLegacySkillNamedMemoryCanBeDeleted(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.insertRaw(`INSERT INTO skills VALUES('memory','d','markdown','i','[]','',0,'2026-01-01T00:00:00.000000000Z')`)

	require.NoError(t, application.NewDeleteSkill(f.skills).Execute(ctx, regressionBotID, "memory"))
	_, err := application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "memory")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)
	changes := f.history()
	require.Len(t, changes, 1)
	assert.Contains(t, changes[0].Before(), `"name":"memory"`, "the deleted row is kept in the history")
}

// TestLegacySkillNamedMemoryCanBeUpdatedAndListed: the legacy skill stays manageable: it is listed, and it can be edited.
func TestLegacySkillNamedMemoryCanBeUpdatedAndListed(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.insertRaw(`INSERT INTO skills VALUES('memory','d','markdown','i','[]','',0,'2026-01-01T00:00:00.000000000Z')`)

	_, err := application.NewUpdateSkill(f.skills).Execute(ctx, regressionBotID, models.SkillSpec{
		Name: "memory", Description: "d2", Kind: models.SkillMarkdown, Instructions: "i2",
	})
	require.NoError(t, err)
	skills, unavailable, err := application.NewListSkills(f.skills).Execute(ctx, regressionBotID)
	require.NoError(t, err)
	assert.Empty(t, unavailable)
	require.Len(t, skills, 1)
	assert.Equal(t, "i2", skills[0].Instructions())
}

// TestLegacySkillNamedMemoryRevertOfDeleteRestoresIt: the reverted delete of a legacy skill brings it back.
func TestLegacySkillNamedMemoryRevertOfDeleteRestoresIt(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.insertRaw(`INSERT INTO skills VALUES('memory','d','markdown','i','[]','',0,'2026-01-01T00:00:00.000000000Z')`)
	require.NoError(t, application.NewDeleteSkill(f.skills).Execute(ctx, regressionBotID, "memory"))
	deleted := f.history()[0]

	_, err := application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, deleted.ID())
	require.NoError(t, err)
	skill, err := application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "memory")
	require.NoError(t, err)
	assert.Equal(t, "i", skill.Instructions())
}

// TestLegacySkillWithANewlineInItsDescriptionCanBeDeleted: a description the rules now refuse does not block the delete.
func TestLegacySkillWithANewlineInItsDescriptionCanBeDeleted(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacySkill("greet", "line one\nline two")

	require.NoError(t, application.NewDeleteSkill(f.skills).Execute(ctx, regressionBotID, "greet"))
	changes := f.history()
	require.Len(t, changes, 1)
	assert.Contains(t, changes[0].Before(), "line one", "the raw description is kept in the history")
}

// TestLegacySkillWithANewlineInItsDescriptionCanBeReplacedWithAValidOne: a valid new value replaces the legacy row.
func TestLegacySkillWithANewlineInItsDescriptionCanBeReplacedWithAValidOne(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacySkill("greet", "line one\nline two")

	_, err := application.NewUpdateSkill(f.skills).Execute(ctx, regressionBotID, models.SkillSpec{
		Name: "greet", Description: "Greets people", Kind: models.SkillMarkdown, Instructions: "Say hi.",
	})
	require.NoError(t, err)
	skill, err := application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "greet")
	require.NoError(t, err)
	assert.Equal(t, "Greets people", skill.Description())
	changes := f.history()
	require.Len(t, changes, 1)
	assert.Contains(t, changes[0].Before(), "line one", "the raw description before the change is kept")
}

// TestSkillManageEditFixesALegacyDescriptionWithAValidOne: the tool can repair the row by naming the new description.
func TestSkillManageEditFixesALegacyDescriptionWithAValidOne(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacySkill("greet", "line one\nline two")
	provider := application.NewToolRegistry(application.NewSkillManageTools(f.skills))
	var edit outbound.Tool
	for _, tool := range provider.For(ctx, f.bot) {
		edit = tool
	}
	require.NotNil(t, edit)

	_, err := edit.Execute(ctx, []byte(`{"action":"edit","name":"greet","description":"Greets people"}`))
	require.NoError(t, err)
	skill, err := application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "greet")
	require.NoError(t, err)
	assert.Equal(t, "Greets people", skill.Description())
	assert.Equal(t, "i", skill.Instructions(), "the fields not named are kept")
}

// TestLegacyLongMemoryCanBeDeleted: a memory row over the length limit stays deletable, and its content is kept in the history.
func TestLegacyLongMemoryCanBeDeleted(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacyMemory("old1", strings.Repeat("x", 20001))

	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, regressionBotID, "old1"))
	changes := f.history()
	require.Len(t, changes, 1)
	assert.Contains(t, changes[0].Before(), `"id":"old1"`)
	assert.Contains(t, changes[0].Before(), strings.Repeat("x", 20001), "the whole raw content is kept in the history")
}

// TestLegacyLongMemoryCanBeReplacedWithAValidOne: a valid new content replaces a legacy row over the length limit.
func TestLegacyLongMemoryCanBeReplacedWithAValidOne(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacyMemory("old1", strings.Repeat("x", 20001))

	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, regressionBotID, "old1", "short fact")
	require.NoError(t, err)
	memories, err := application.NewListMemories(f.deps).Execute(ctx, regressionBotID)
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, "short fact", memories[0].Content())
}

// TestRevertOfDeletingALegacyLongMemoryRefusesAndDestroysNothing: a state that no longer validates is not restored; the
// revert says so and changes nothing.
func TestRevertOfDeletingALegacyLongMemoryRefusesAndDestroysNothing(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacyMemory("old1", strings.Repeat("x", 20001))
	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, regressionBotID, "old1"))
	deleted := f.history()[0]

	_, err := application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, deleted.ID())
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory, "the refusal says the state no longer validates")
	memories, err := application.NewListMemories(f.deps).Execute(ctx, regressionBotID)
	require.NoError(t, err)
	assert.Empty(t, memories)
	assert.False(t, f.history()[0].Reverted(), "a refused revert is not recorded")
}

// TestRevertOfAnUpdateOverALegacyLongMemoryRefusesAndKeepsTheNewContent: undoing a replacement that would bring back an
// invalid row is refused, and the newer content stays.
func TestRevertOfAnUpdateOverALegacyLongMemoryRefusesAndKeepsTheNewContent(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacyMemory("old1", strings.Repeat("x", 20001))
	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, regressionBotID, "old1", "short fact")
	require.NoError(t, err)
	update := f.history()[0]

	_, err = application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, update.ID())
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)
	memories, err := application.NewListMemories(f.deps).Execute(ctx, regressionBotID)
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, "short fact", memories[0].Content())
}

// TestRevertOfDeletingALegacyNewlineSkillRefusesExplicitly: a skill row that no longer validates is not restored.
func TestRevertOfDeletingALegacyNewlineSkillRefusesExplicitly(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	f.legacySkill("greet", "line one\nline two")
	require.NoError(t, application.NewDeleteSkill(f.skills).Execute(ctx, regressionBotID, "greet"))
	deleted := f.history()[0]

	_, err := application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, deleted.ID())
	assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
	_, err = application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "greet")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound, "nothing is restored")
}

// TestRevertOfChangesRecordedInThePreviousSnapshotFormat: the history written before the raw reads encodes the times with
// trailing zeros trimmed and an empty command as null. Those entries revert like the others, and a real later change to the
// row is still refused.
func TestRevertOfChangesRecordedInThePreviousSnapshotFormat(t *testing.T) {
	f := newRegressionFixture(t, models.ModelRef{})
	ctx := context.Background()
	const memoryState = `{"id":"m1","content":"old format","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`
	const skillState = `{"name":"greet","description":"Greets","kind":"markdown","instructions":"Say hi.","command":null,"input_schema":"","timeout_seconds":0,"updated_at":"2026-01-01T00:00:00Z"}`
	const insertChange = `INSERT INTO changes (id, entity, entity_key, action, actor, before_state, after_state, reverts, reverted_by, created_at) VALUES (?, ?, ?, 'create', 'bot', '', ?, '', '', '2026-01-01T00:00:00.000000000Z')`
	f.insertRaw(`INSERT INTO memories (id, content, created_at, updated_at) VALUES ('m1', 'old format', '2026-01-01T00:00:00.000000000Z', '2026-01-01T00:00:00.000000000Z')`)
	f.insertRaw(`INSERT INTO skills VALUES('greet', 'Greets', 'markdown', 'Say hi.', '[]', '', 0, '2026-01-01T00:00:00.000000000Z')`)
	f.insertRaw(insertChange, "c-mem", "memory", "m1", memoryState)
	f.insertRaw(insertChange, "c-skill", "skill", "greet", skillState)

	_, err := application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, "c-mem")
	require.NoError(t, err, "a memory created in the previous format reverts")
	memories, err := application.NewListMemories(f.deps).Execute(ctx, regressionBotID)
	require.NoError(t, err)
	assert.Empty(t, memories)

	_, err = application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, "c-skill")
	require.NoError(t, err, "a skill created in the previous format reverts")
	_, err = application.NewGetSkill(f.skills).Execute(ctx, regressionBotID, "greet")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)

	// A real later change still refuses the revert.
	f.insertRaw(`INSERT INTO memories (id, content, created_at, updated_at) VALUES ('m2', 'old format', '2026-01-01T00:00:00.000000000Z', '2026-01-01T00:00:00.000000000Z')`)
	f.insertRaw(insertChange, "c-m2", "memory", "m2", `{"id":"m2","content":"old format","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`)
	_, err = application.NewUpdateMemory(f.deps).Execute(ctx, regressionBotID, "m2", "newer")
	require.NoError(t, err)
	_, err = application.NewRevertChange(f.deps).Execute(ctx, regressionBotID, "c-m2")
	assert.ErrorIs(t, err, berrors.ErrRevertConflict, "a later change to the row is not undone")
}
