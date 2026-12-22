package bots_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// regressionBotID is the bot of the regression fixtures; its file is <dir>/<id>.db.
const regressionBotID = "self"

// regressionFixture is one bot with its own memory folder, saved in a real SQLite database.
type regressionFixture struct {
	t      *testing.T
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
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	deps := application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: gatedEmbedders{embedder: instantEmbedder{}}, Clock: toolClock{}, IDs: &toolIDs{},
	}
	return regressionFixture{t: t, deps: deps, skills: application.SkillDeps{Memory: deps, Paths: tools.ScriptPolicy{}}, bot: bot}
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

// gatedEmbedders hands out one embedder for any model.
type gatedEmbedders struct{ embedder outbound.Embedder }

// For returns the embedder.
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
