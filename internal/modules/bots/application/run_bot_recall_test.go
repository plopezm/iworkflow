package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// assertNoRecall checks that the first model call got no memories block.
func assertNoRecall(t *testing.T, env runEnv) {
	t.Helper()
	require.NotEmpty(t, env.chat.requests)
	for _, message := range env.chat.requests[0].Messages {
		assert.NotContains(t, message.Content, "<memories>", "a run whose recall failed carries no memories")
	}
}

func TestRunBotRecallsMemoriesForEmbeddingsOnlyBot(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{Embedding: models.ModelRef{ProviderID: "e", Model: "emb"}})
	_, err := application.NewSaveMemory(env.mem).Execute(context.Background(), "b1", "alpha coffee")
	require.NoError(t, err)
	env.chat.steps = []chatStep{answer("ok")}

	res, err := runOnce(t, env, "alpha")

	require.NoError(t, err)
	assert.Empty(t, res.Warnings)
	system := env.chat.requests[0].Messages[0]
	assert.Contains(t, system.Content, "alpha coffee", "a bot with an embeddings model recalls even with the memory toolset off")
}

func TestRunBotDegradesWhenRecallSearchFails(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolMemory}})
	env.stores.failSearch = errDisk
	env.chat.steps = []chatStep{answer("still answering")}

	res, err := runOnce(t, env, "coffee")

	require.NoError(t, err, "a failed recall does not abort the run")
	assert.Equal(t, "still answering", res.Text)
	require.Len(t, res.Warnings, 1)
	assert.Contains(t, res.Warnings[0], "disk on fire", "the failure is reported in the result, not hidden")
	assertNoRecall(t, env)
	assert.Len(t, env.stores.stores["b1"].messages, 2, "the user message and the answer are still recorded")
}

func TestRunBotDegradesWhenRecallCannotOpenTheStore(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	// The first open records the user message, the second one is the recall, the third records the answer.
	env.stores.failOpen = errDisk
	env.stores.failOpenCall = 2
	env.chat.steps = []chatStep{answer("still answering")}

	res, err := runOnce(t, env, "coffee")

	require.NoError(t, err, "a recall that cannot open the store does not abort the run")
	assert.Equal(t, "still answering", res.Text)
	require.Len(t, res.Warnings, 1)
	assert.Contains(t, res.Warnings[0], "disk on fire")
	assertNoRecall(t, env)
	assert.Len(t, env.stores.stores["b1"].messages, 2, "the answer is recorded after the failed recall")
}

func TestRunBotWarnsWhenVectorRecallFallsBackToLexical(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{
		Embedding: models.ModelRef{ProviderID: "e", Model: "emb"},
		Toolsets:  []models.Toolset{models.ToolMemory},
	})
	_, err := application.NewSaveMemory(env.mem).Execute(context.Background(), "b1", "alpha coffee")
	require.NoError(t, err)
	env.mem.Embedders.(*fakeEmbedders).embedder.fail = errDisk
	env.chat.steps = []chatStep{answer("ok")}

	res, err := runOnce(t, env, "alpha")

	require.NoError(t, err)
	require.Len(t, res.Warnings, 1, "the vector ranking failed, so the answer is lexical and the run says so")
	assert.Contains(t, res.Warnings[0], "disk on fire")
	system := env.chat.requests[0].Messages[0]
	assert.Contains(t, system.Content, "alpha coffee", "the lexical ranking still recalls the memory")
}
