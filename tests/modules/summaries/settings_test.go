package summaries_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence"
)

// captureSwitchKey is the app_preferences key of the agent switch.
const captureSwitchKey = "summaries.use_agent"

func storedPreference(t *testing.T, handle *sql.DB, key string) (string, bool) {
	t.Helper()
	var value string
	err := handle.QueryRowContext(context.Background(), `SELECT value FROM app_preferences WHERE key = ?`, key).Scan(&value)
	if err != nil {
		require.ErrorIs(t, err, sql.ErrNoRows)
		return "", false
	}
	return value, true
}

// The switch is off by default: an unset switch is off, and the choice survives a new repository over the same database.
func TestSettingIsOffByDefaultAndStoresTheChoice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewSettingRepository(handle)

	enabled, err := store.Enabled(ctx)
	require.NoError(t, err)
	assert.False(t, enabled, "an unset switch is off")

	require.NoError(t, store.SetEnabled(ctx, true))
	value, found := storedPreference(t, handle, captureSwitchKey)
	require.True(t, found)
	assert.Equal(t, "true", value)

	reopened := persistence.NewSettingRepository(handle)
	enabled, err = reopened.Enabled(ctx)
	require.NoError(t, err)
	assert.True(t, enabled, "the choice is read back by another repository")

	require.NoError(t, reopened.SetEnabled(ctx, false))
	enabled, err = store.Enabled(ctx)
	require.NoError(t, err)
	assert.False(t, enabled)
}

// Only the stored value "true" turns the switch on; any other stored value is off.
func TestSettingIsOnlyOnForAnExplicitTrue(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		stored  string
		enabled bool
	}{
		"true":          {stored: "true", enabled: true},
		"false":         {stored: "false", enabled: false},
		"empty":         {stored: "", enabled: false},
		"unknown value": {stored: "yes", enabled: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			handle := dbtest.New(t)
			_, err := handle.ExecContext(ctx, `INSERT INTO app_preferences (key, value) VALUES (?, ?)`, captureSwitchKey, tc.stored)
			require.NoError(t, err)

			enabled, err := persistence.NewSettingRepository(handle).Enabled(ctx)

			require.NoError(t, err)
			assert.Equal(t, tc.enabled, enabled)
		})
	}
}

// The switch shares app_preferences with the other switches: turning it off leaves them alone.
func TestSettingLeavesTheOtherPreferencesAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	_, err := handle.ExecContext(ctx, `INSERT INTO app_preferences (key, value) VALUES ('tasks.prune_merged', 'false')`)
	require.NoError(t, err)

	require.NoError(t, persistence.NewSettingRepository(handle).SetEnabled(ctx, false))

	value, found := storedPreference(t, handle, "tasks.prune_merged")
	require.True(t, found)
	assert.Equal(t, "false", value)
}

// The key points table of the previous design is gone once the migrations have run.
func TestKeyPointsTableIsDropped(t *testing.T) {
	t.Parallel()
	handle := dbtest.New(t)

	var count int
	err := handle.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'task_key_points'`).Scan(&count)

	require.NoError(t, err)
	assert.Zero(t, count)
}

// The agent is empty by default, is stored under its own keys and is read back by another repository.
func TestAgentChoiceDefaultsToEmptyAndIsStored(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewSettingRepository(handle)

	choice, err := store.Choice(ctx)
	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{}, choice, "no agent is chosen by default")

	require.NoError(t, store.SetChoice(ctx, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}))
	runtime, _ := storedPreference(t, handle, "summaries.agent_runtime")
	model, _ := storedPreference(t, handle, "summaries.agent_model")
	assert.Equal(t, "pi", runtime)
	assert.Equal(t, "anthropic/haiku", model)

	choice, err = persistence.NewSettingRepository(handle).Choice(ctx)
	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}, choice)

	require.NoError(t, store.SetChoice(ctx, outbound.AgentChoice{}))
	choice, err = store.Choice(ctx)
	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{}, choice, "going back to the default clears the choice")

	enabled, err := store.Enabled(ctx)
	require.NoError(t, err)
	assert.False(t, enabled, "the agent keys do not touch the switch")
}

// The effort is stored under its own key, is read back by another repository and is cleared with the rest of the choice.
func TestAgentThinkingIsStoredAndCleared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewSettingRepository(handle)

	require.NoError(t, store.SetChoice(ctx, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"}))
	thinking, _ := storedPreference(t, handle, "summaries.agent_thinking")
	assert.Equal(t, "low", thinking)

	choice, err := persistence.NewSettingRepository(handle).Choice(ctx)
	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"}, choice)

	require.NoError(t, store.SetChoice(ctx, outbound.AgentChoice{Runtime: "pi"}))
	choice, err = store.Choice(ctx)
	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi"}, choice, "a choice without effort clears the stored effort")
}
