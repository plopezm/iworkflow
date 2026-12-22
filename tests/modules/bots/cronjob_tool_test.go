package bots_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// cronToolFor builds the cronjob_manage tool of the fixture's scheduler, offered to a bot with the cronjob_manage toolset.
// The bot is the given id; the tool reads only its id.
func cronToolFor(t *testing.T, f *schFixture, botID string) (outbound.Tool, models.Bot) {
	t.Helper()
	bot, err := models.NewBot(botID, models.BotSpec{
		Name: botID, Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/" + botID,
		Toolsets: []models.Toolset{models.ToolCronJobs},
	})
	require.NoError(t, err)
	registry := application.NewToolRegistry(tools.NewCronJobTools(application.NewScheduleUseCases(f.deps)))
	offered := registry.For(context.Background(), bot)
	require.Len(t, offered, 1)
	require.Equal(t, "cronjob_manage", offered[0].Name())
	return offered[0], bot
}

// callTool runs a tool with the arguments encoded as JSON.
func callTool(t *testing.T, tool outbound.Tool, args map[string]any) (string, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	return tool.Execute(context.Background(), raw)
}

func TestCronJobToolCreatesListsAndDeletesTheBotsOwnSchedules(t *testing.T) {
	f := newSchFixture(t, false)
	tool, _ := cronToolFor(t, f, "alpha")

	out, err := callTool(t, tool, map[string]any{
		"action": "create", "name": "Inbox", "prompt": "Check the inbox.", "when": "cada día a las 9:00", "skills": []string{"triage"},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "0 9 * * *", "the answer says when the schedule runs")
	schedules, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	require.Len(t, schedules, 1)
	id := schedules[0].Schedule.ID()
	assert.Contains(t, out, id)

	listed, err := callTool(t, tool, map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, listed, "Inbox")
	assert.Contains(t, listed, id)

	_, err = callTool(t, tool, map[string]any{"action": "pause", "id": id})
	require.NoError(t, err)
	_, err = callTool(t, tool, map[string]any{"action": "edit", "id": id, "when": "cada hora"})
	require.NoError(t, err)
	edited, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	require.Len(t, edited, 1)
	assert.True(t, edited[0].Schedule.Paused(), "editing keeps the pause")
	assert.Equal(t, "0 * * * *", edited[0].Schedule.Cron())

	_, err = callTool(t, tool, map[string]any{"action": "resume", "id": id})
	require.NoError(t, err)
	_, err = callTool(t, tool, map[string]any{"action": "delete", "id": id})
	require.NoError(t, err)
	gone, err := callTool(t, tool, map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.NotContains(t, gone, id)
}

func TestCronJobToolCannotTouchAnotherBotsSchedule(t *testing.T) {
	f := newSchFixture(t, false)
	alpha, _ := cronToolFor(t, f, "alpha")
	beta, _ := cronToolFor(t, f, "beta")
	_, err := callTool(t, alpha, map[string]any{"action": "create", "name": "Mine", "prompt": "x", "when": "cada hora"})
	require.NoError(t, err)
	schedules, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	id := schedules[0].Schedule.ID()

	for _, args := range []map[string]any{
		{"action": "edit", "id": id, "name": "Taken"},
		{"action": "pause", "id": id},
		{"action": "resume", "id": id},
		{"action": "run_now", "id": id},
		{"action": "delete", "id": id},
	} {
		_, err := callTool(t, beta, args)
		require.Error(t, err, "%v must not reach another bot's schedule", args["action"])
		assert.Contains(t, err.Error(), "not found")
	}
	list, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	require.Len(t, list, 1, "the schedule survived")
	assert.Equal(t, "Mine", list[0].Schedule.Name())
	assert.False(t, list[0].Schedule.Paused())
}

func TestCronJobToolReportsBadArgumentsToTheModel(t *testing.T) {
	f := newSchFixture(t, false)
	tool, _ := cronToolFor(t, f, "alpha")
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"not json", `{"action":`, "invalid arguments"},
		{"unknown action", `{"action":"explode"}`, "action"},
		{"create without when", `{"action":"create","name":"n","prompt":"p"}`, "when"},
		{"create with too many skills", `{"action":"create","name":"n","prompt":"p","when":"cada hora","skills":["a1","a2","a3","a4","a5","a6","a7","a8","a9","a10","a11"]}`, "skills"},
		{"stop without an execution", `{"action":"stop"}`, "execution_id"},
		{"run_now without an id", `{"action":"run_now"}`, "id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tool.Execute(context.Background(), json.RawMessage(tc.raw))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	list, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	assert.Empty(t, list, "refused calls store nothing")
}

func TestCronJobToolRunsNowAndStopsAStartedRun(t *testing.T) {
	f := newSchFixture(t, false)
	f.runner.block = make(chan struct{})
	f.start()
	tool, _ := cronToolFor(t, f, "alpha")
	_, err := callTool(t, tool, map[string]any{"action": "create", "name": "Long", "prompt": "work", "when": "cada hora"})
	require.NoError(t, err)
	schedules, err := f.list.Execute(context.Background(), "alpha")
	require.NoError(t, err)
	id := schedules[0].Schedule.ID()

	out, err := callTool(t, tool, map[string]any{"action": "run_now", "id": id})
	require.NoError(t, err)
	<-f.runner.started
	history, err := f.executions.Execute(context.Background(), "alpha", id, 5)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Contains(t, out, history[0].ID(), "the answer names the run so it can be stopped")

	_, err = callTool(t, tool, map[string]any{"action": "stop", "execution_id": history[0].ID()})
	require.NoError(t, err)
	assert.Equal(t, models.ExecutionStopped, f.awaitStatus("alpha", id, models.ExecutionStopped).Status())
}

func TestCronJobToolIsOfferedOnlyToBotsWithTheToolset(t *testing.T) {
	f := newSchFixture(t, false)
	bot, err := models.NewBot("gamma", models.BotSpec{
		Name: "gamma", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/gamma", Toolsets: []models.Toolset{models.ToolNotify},
	})
	require.NoError(t, err)
	registry := application.NewToolRegistry(tools.NewCronJobTools(application.NewScheduleUseCases(f.deps)))
	assert.Empty(t, registry.For(context.Background(), bot))

	tool, _ := cronToolFor(t, f, "alpha")
	var schema map[string]any
	require.NoError(t, json.Unmarshal(tool.Schema(), &schema))
	assert.True(t, strings.Contains(tool.Description(), "schedule"))
}
