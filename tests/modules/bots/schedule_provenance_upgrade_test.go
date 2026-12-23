package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// TestExistingSchedulesKeepTheirBehaviourAfterTheUpgrade: a schedule stored before the provenance columns existed reads
// back as the user's prompt, unmarked, as it always was.
func TestExistingSchedulesKeepTheirBehaviourAfterTheUpgrade(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, 20261224130000)
	_, err := handle.ExecContext(ctx, `
		INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p1', 'P', 'openai', 'https://api.example.com/v1', 'api_key', 'k');
		INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir, toolsets) VALUES ('b1', 'Bot', 'p1', 'm', '/work', '[]');
		INSERT INTO bot_schedules (id, bot_id, name, prompt, kind, cron_expr, timezone, created_at, updated_at)
			VALUES ('s-old', 'b1', 'Old', 'Check https://news.example.com/a', 'recurring', '0 9 * * *', 'UTC', '2026-12-01T09:00:00.000000000Z', '2026-12-01T09:00:00.000000000Z');`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	schedule, err := persistence.NewRepository(handle).GetSchedule(ctx, "b1", "s-old")
	require.NoError(t, err)
	assert.False(t, schedule.PromptByBot(), "an existing prompt is the user's, as before")
	assert.False(t, schedule.InheritsMark())
	assert.Equal(t, "Check https://news.example.com/a", schedule.Prompt())
}

// TestScheduleProvenanceDownRemovesItsColumnsAndKeepsSchedules: reverting the step drops the two columns and keeps the
// schedules and their prompts. The code that reads them is reverted with the step, as any rollback is.
func TestScheduleProvenanceDownRemovesItsColumnsAndKeepsSchedules(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, 20261224130000)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `
		INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p1', 'P', 'openai', 'https://api.example.com/v1', 'api_key', 'k');
		INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir, toolsets) VALUES ('b1', 'Bot', 'p1', 'm', '/work', '[]');
		INSERT INTO bot_schedules (id, bot_id, name, prompt, kind, cron_expr, timezone, created_at, updated_at, prompt_by_bot, inherits_mark)
			VALUES ('s-new', 'b1', 'New', 'Check it', 'recurring', '0 9 * * *', 'UTC', '2026-12-01T09:00:00.000000000Z', '2026-12-01T09:00:00.000000000Z', 1, 1);`)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, 20261224130000)
	require.NoError(t, err)

	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_schedules') WHERE name IN ('prompt_by_bot', 'inherits_mark')`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_schedules WHERE id = 's-new' AND prompt = 'Check it'`))
}
