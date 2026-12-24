package di_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// callsReply is the reply of a model that asks for several tool calls in one turn, in order.
func callsReply(t *testing.T, calls ...map[string]any) string {
	t.Helper()
	var list []map[string]any
	for i, call := range calls {
		argsJSON, err := json.Marshal(call["args"])
		require.NoError(t, err)
		list = append(list, map[string]any{
			"id": "call-" + string(rune('a'+i)), "type": "function",
			"function": map[string]any{"name": call["name"], "arguments": string(argsJSON)},
		})
	}
	raw, err := json.Marshal(map[string]any{"role": "assistant", "content": nil, "tool_calls": list})
	require.NoError(t, err)
	return string(raw)
}

// TestCronjobCreatedAfterAWebReadInTheSameTurnInheritsTheMark: a web read and a cronjob_manage create in one model turn: the
// schedule the bot creates is marked, and the bot's prompt is not the user's.
func TestCronjobCreatedAfterAWebReadInTheSameTurnInheritsTheMark(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	model := scriptedModel(t,
		callsReply(t,
			map[string]any{"name": "http_request", "args": map[string]any{"url": "http://127.0.0.1:1/"}},
			map[string]any{"name": "cronjob_manage", "args": map[string]any{
				"action": "create", "name": "Digest", "prompt": "Summarize the news.", "when": "0 9 * * *",
			}},
		),
		textReply(t, "scheduled"),
	)
	module, err := di.NewModule(handle, t.TempDir(), nil)
	require.NoError(t, err)
	botID := newProvenanceBot(t, ctx, module, model)

	_, err = module.RunBot.Execute(ctx, application.RunInput{BotID: botID, Text: "set up the digest", Instruction: "set up the digest", Kind: models.SessionChat})
	require.NoError(t, err)

	views, err := module.Schedules.List.Execute(ctx, botID)
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.True(t, views[0].Schedule.InheritsMark(), "the schedule inherits the mark of its conversation")
	assert.True(t, views[0].Schedule.PromptByBot())
}

// newProvenanceBot stores a provider at the model and a bot with the web, http and cronjob toolsets.
func newProvenanceBot(t *testing.T, ctx context.Context, module *di.Module, baseURL string) string {
	t.Helper()
	_, err := module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: baseURL, Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: providers[0].ID(), Model: "llama3"}, Workdir: t.TempDir(),
		Toolsets: []models.Toolset{models.ToolWeb, models.ToolHTTP, models.ToolCronJobs},
	})
	require.NoError(t, err)
	return bot.ID()
}
