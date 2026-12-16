package summaries_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence"
)

// captureSwitchKey is the app_preferences key of the summary block switch.
const captureSwitchKey = "summaries.key_points"

// fakeReplies serves the same agent messages for every task.
type fakeReplies struct{ texts []string }

func (f fakeReplies) AssistantReplies(context.Context, string) ([]string, error) {
	return f.texts, nil
}

// oneTask lists and finds the single task of the test.
type oneTask struct{ info outbound.TaskInfo }

func (f oneTask) List(context.Context) ([]outbound.TaskInfo, error) {
	return []outbound.TaskInfo{f.info}, nil
}

func (f oneTask) Get(_ context.Context, id string) (outbound.TaskInfo, bool, error) {
	if id != f.info.ID {
		return outbound.TaskInfo{}, false, nil
	}
	return f.info, true, nil
}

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

// With the switch off, a finished task gets no key points, even when its agent wrote a summary block.
func TestCaptureWithTheSwitchOffSavesNoKeyPoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	taskID := seedTask(t, handle)
	source := oneTask{info: outbound.TaskInfo{ID: taskID, Title: "title", Prompt: "prompt", Status: "merged", Dir: "/wt"}}
	replies := fakeReplies{texts: []string{"Done.\n<task_summary>\n- Adds the login form\n</task_summary>"}}
	settings := persistence.NewSettingRepository(handle)
	points := persistence.NewKeyPointRepository(handle)
	now := func() time.Time { return time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC) }
	capture := application.NewCaptureKeyPoints(source, replies, settings, points, now)

	require.NoError(t, settings.SetEnabled(ctx, false))
	require.NoError(t, capture.Execute(ctx, taskID))
	_, found, err := points.Get(ctx, taskID)
	require.NoError(t, err)
	assert.False(t, found, "nothing is saved while the switch is off")

	require.NoError(t, settings.SetEnabled(ctx, true))
	require.NoError(t, capture.Execute(ctx, taskID))
	saved, found, err := points.Get(ctx, taskID)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "- Adds the login form", saved)
}
