package bots_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// wallClock is the clock of the guards built in these tests.
type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

// failingSink is an audit sink that cannot write.
type failingSink struct{}

func (failingSink) Record(context.Context, guard.Event) error {
	return errors.New("audit sink unavailable")
}

// A notification that cannot be written is reported as the write failure it is. Only a missing bot is "bot not found".
func TestNotificationWriteFailureIsNotReportedAsMissingBot(t *testing.T) {
	ctx := context.Background()
	env := screenSetup(t)
	repo := persistence.NewRepository(env.db)
	note, err := models.NewNotification("note-1", "helper", "Title", "Body", time.Now())
	require.NoError(t, err)

	_, err = env.db.ExecContext(ctx, `CREATE TRIGGER refuse_notes BEFORE INSERT ON bot_notifications BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	require.NoError(t, err)
	err = repo.SaveNotification(ctx, note)
	require.Error(t, err)
	assert.NotErrorIs(t, err, berrors.ErrBotNotFound, "a failed write is not a missing bot")
	assert.ErrorIs(t, err, berrors.ErrRepository)
	assert.ErrorContains(t, err, "disk full")
}

// A notification for a bot that does not exist is still reported as a missing bot.
func TestNotificationForAMissingBotIsReportedAsMissingBot(t *testing.T) {
	env := screenSetup(t)
	note, err := models.NewNotification("note-2", "no-such-bot", "Title", "Body", time.Now())
	require.NoError(t, err)
	err = persistence.NewRepository(env.db).SaveNotification(context.Background(), note)
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
}

// A notification id that is already stored is refused as such, so a notice is stored once.
func TestNotificationIDIsStoredOnce(t *testing.T) {
	ctx := context.Background()
	env := screenSetup(t)
	repo := persistence.NewRepository(env.db)
	note, err := models.NewNotification("note-3", "helper", "Title", "Body", time.Now())
	require.NoError(t, err)
	require.NoError(t, repo.SaveNotification(ctx, note))
	assert.ErrorIs(t, repo.SaveNotification(ctx, note), berrors.ErrNotificationExists)
}

// The book keeps the audit failure of a pending call and of a refused one: the caller learns that the record was not written.
func TestToolApprovalBookKeepsTheAuditFailureOfPendingAndDeniedCalls(t *testing.T) {
	ctx := context.Background()
	env := screenSetup(t)
	failing, err := guard.NewGuard(guard.Config{
		Roots:   func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store:   env.permStore,
		Auditor: failingSink{},
		Clock:   wallClock{},
	})
	require.NoError(t, err)
	book, err := persistence.NewToolApprovalBook(env.permStore, failing)
	require.NoError(t, err)
	call := outbound.ToolCall{BotID: "helper", Scope: "integrations:github.create_issue:owner/repo", Summary: "Create issue", Arguments: []byte(`{"title":"x"}`)}

	pending := book.Authorize(ctx, call)
	var pendingErr *berrors.ApprovalPendingError
	require.ErrorAs(t, pending, &pendingErr, "the pending request is still returned")
	assert.ErrorContains(t, pending, "audit sink unavailable")

	target, err := guard.ToolRequestTarget(call.Scope, call.Arguments)
	require.NoError(t, err)
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionTool, Target: target, Summary: "Create issue"}), &required)
	require.NoError(t, env.guard.Resolve(ctx, required.PendingID, guard.DecisionDeny, "user"))
	refused := book.Authorize(ctx, call)
	require.ErrorIs(t, refused, berrors.ErrApprovalDenied)
	assert.ErrorContains(t, refused, "audit sink unavailable")
}

// A start of a task is a tool request that never offers an allow-always answer, and the screen says so. An integration write keeps
// the answer.
func TestPermissionsScreenOffersOnlyOneTimeAnswersForAgentStarts(t *testing.T) {
	ctx := context.Background()
	env := screenSetup(t)
	const start = "tasks:start:4f1c2b3a-0000-4000-8000-000000000001"
	startTarget, err := guard.ToolRequestTarget(start, []byte(`{"task_id":"x"}`))
	require.NoError(t, err)
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionTool, Target: startTarget, Summary: "Start the task"}), &required)
	startPending := string(required.PendingID)

	writeTarget, err := guard.ToolRequestTarget("integrations:github.create_issue:owner/repo", []byte(`{"title":"x"}`))
	require.NoError(t, err)
	require.ErrorAs(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionTool, Target: writeTarget, Summary: "Create issue"}), &required)
	writePending := string(required.PendingID)

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.NotContains(t, body, fmt.Sprintf(`id="permission-allow-always-%s"`, startPending), "no allow-always button for an agent start")
	assert.Contains(t, body, fmt.Sprintf(`id="permission-allow-once-%s"`, startPending))
	assert.Contains(t, body, "Allow always is not offered for this action", "the screen tells the user why")
	assert.Contains(t, body, fmt.Sprintf(`id="permission-allow-always-%s"`, writePending), "an integration write keeps allow always")
}

// The intro of the screen says that tool actions wait here too.
func TestPermissionsIntroMentionsToolActions(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "runs a tool action")
}
