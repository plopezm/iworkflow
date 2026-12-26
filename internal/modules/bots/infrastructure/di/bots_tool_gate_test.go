package di_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

const (
	issueScope   = "integrations:github.create_issue:owner/repo"
	issueArgs    = `{"title":"Fix login"}`
	issueSummary = "Create issue in owner/repo: Fix login"
	issueResult  = "issue created"
)

// toolEnv is a module with one bot, and the tool action of the tests, which counts its runs.
type toolEnv struct {
	module *di.Module
	ctx    context.Context
	bot    string
	ran    int
}

func newToolEnv(t *testing.T) *toolEnv {
	t.Helper()
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	return &toolEnv{module: module, ctx: ctx, bot: scheduleBot(t, ctx, module, answerServer(t, "ok").URL)}
}

// call is the tool call of the tests, with the arguments as the model sent them.
func (e *toolEnv) call(scope string, args string) outbound.ToolCall {
	return outbound.ToolCall{BotID: e.bot, Scope: scope, Summary: issueSummary, Arguments: []byte(args)}
}

// run asks the gate to run the issue action with the arguments.
func (e *toolEnv) run(t *testing.T, args string) (string, error) {
	t.Helper()
	return e.module.ToolGate.Run(e.ctx, e.call(issueScope, args), func(context.Context) (string, error) {
		e.ran++
		return issueResult, nil
	})
}

// pendingOf returns the id of the pending request that err reports.
func pendingOf(t *testing.T, err error) string {
	t.Helper()
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	var pending *berrors.ApprovalPendingError
	require.ErrorAs(t, err, &pending)
	require.NotEmpty(t, pending.RequestID)
	return pending.RequestID
}

// decide answers the request as the user does on the permissions screen.
func (e *toolEnv) decide(t *testing.T, id string, decision outbound.PermissionDecision) {
	t.Helper()
	require.NoError(t, e.module.DecidePermission.Execute(e.ctx, id, decision))
}

// notes returns the notifications of the bot, newest first.
func (e *toolEnv) notes(t *testing.T) []models.Notification {
	t.Helper()
	notes, err := e.module.ListNotifies.Execute(e.ctx, e.bot, 50)
	require.NoError(t, err)
	return notes
}

// A call that needs the user's approval is not run: it is pending, the model is told so with the request id, and the user
// is notified once, however often the call is repeated while the request is open.
func TestToolActionWaitsForApprovalAndNotifiesOnce(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.run(t, issueArgs)
	id := pendingOf(t, err)
	assert.Equal(t, 0, e.ran, "the action does not run before the user allows it")
	assert.Contains(t, err.Error(), id, "the model reads the request id")
	assert.Contains(t, err.Error(), "repeat", "the model is told to repeat the call later")

	notes := e.notes(t)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].Body(), issueSummary, "the notice says what is pending")
	assert.Contains(t, notes[0].Body(), id, "the notice names the request")

	_, err = e.run(t, issueArgs)
	assert.Equal(t, id, pendingOf(t, err), "the same open request is reused")
	assert.Len(t, e.notes(t), 1, "the same open request is not notified twice")
	assert.Equal(t, 0, e.ran)
}

// A one-time answer runs that exact call once; the next identical call asks again with a new request that is notified too.
func TestAllowOnceRunsTheExactCallOnce(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.run(t, issueArgs)
	id := pendingOf(t, err)
	e.decide(t, id, outbound.DecisionAllowOnce)

	out, err := e.run(t, issueArgs)
	require.NoError(t, err)
	assert.Equal(t, issueResult, out)
	assert.Equal(t, 1, e.ran)

	_, err = e.run(t, issueArgs)
	again := pendingOf(t, err)
	assert.NotEqual(t, id, again, "the spent answer asks again")
	assert.Len(t, e.notes(t), 2, "the new request is notified")

	_, err = e.run(t, `{"title":"Another"}`)
	pendingOf(t, err)
	assert.Equal(t, 1, e.ran, "other arguments were never allowed")
}

// An always answer covers every call of its scope, and no call of another scope.
func TestAllowAlwaysCoversEveryCallOfTheScope(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.run(t, issueArgs)
	e.decide(t, pendingOf(t, err), outbound.DecisionAllowAlways)

	for _, args := range []string{issueArgs, `{"title":"Another"}`} {
		_, err := e.run(t, args)
		require.NoError(t, err)
	}
	assert.Equal(t, 2, e.ran)
	assert.Len(t, e.notes(t), 1, "no new request is notified")

	_, err = e.module.ToolGate.Run(e.ctx, e.call("integrations:github.create_issue:other/repo", `{}`), func(context.Context) (string, error) {
		e.ran++
		return issueResult, nil
	})
	pendingOf(t, err)
	assert.Equal(t, 2, e.ran, "another scope still asks")
}

// A refused call is refused again without a new request, and its action never runs.
func TestDeniedCallNeverRuns(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.run(t, issueArgs)
	e.decide(t, pendingOf(t, err), outbound.DecisionDeny)

	_, err = e.run(t, issueArgs)
	require.ErrorIs(t, err, berrors.ErrApprovalDenied)
	assert.Equal(t, 0, e.ran)
	assert.Len(t, e.notes(t), 1, "a refused call is not notified again")
	view, err := e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, view.Open)
}

// The permissions screen shows the summary of the request and its kind.
func TestPermissionsScreenShowsTheToolSummary(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.run(t, issueArgs)
	pendingOf(t, err)

	view, err := e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	require.Len(t, view.Open, 1)
	assert.Equal(t, issueSummary, view.Open[0].Summary)
	assert.Equal(t, "tool", view.Open[0].Action)
	assert.True(t, strings.HasPrefix(view.Open[0].Target, issueScope+"\n"), "the target names the scope before its digest")
}

// A call the store cannot describe is refused before anything is stored or notified.
func TestInvalidToolCallStoresNothing(t *testing.T) {
	e := newToolEnv(t)
	_, err := e.module.ToolGate.Run(e.ctx, e.call("bad scope", `{}`), func(context.Context) (string, error) {
		e.ran++
		return issueResult, nil
	})
	assert.ErrorIs(t, err, berrors.ErrInvalidToolCall)
	assert.Equal(t, 0, e.ran)
	assert.Empty(t, e.notes(t))
	view, err := e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, view.Open)
}
