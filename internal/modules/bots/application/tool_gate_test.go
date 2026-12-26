package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// gateApprovals answers Authorize with authErr.
type gateApprovals struct {
	authErr error
}

func (a *gateApprovals) Authorize(context.Context, outbound.ToolCall) error { return a.authErr }

// gateNotes keeps the saved notifications by id, as the table does: a second save of an id is berrors.ErrNotificationExists.
// saveErr makes every save fail.
type gateNotes struct {
	saved   map[string]models.Notification
	saveErr error
}

func (n *gateNotes) SaveNotification(_ context.Context, note models.Notification) error {
	if n.saveErr != nil {
		return n.saveErr
	}
	if n.saved == nil {
		n.saved = map[string]models.Notification{}
	}
	if _, dup := n.saved[note.ID()]; dup {
		return berrors.ErrNotificationExists
	}
	n.saved[note.ID()] = note
	return nil
}

func (n *gateNotes) ListNotifications(context.Context, string, int) ([]models.Notification, error) {
	var out []models.Notification
	for _, note := range n.saved {
		out = append(out, note)
	}
	return out, nil
}

// gateBots knows every bot.
type gateBots struct{ outbound.BotRepository }

func (gateBots) GetBot(context.Context, string) (models.Bot, error) { return models.Bot{}, nil }

type gateClock struct{}

func (gateClock) Now() time.Time                       { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }
func (gateClock) After(time.Duration) <-chan time.Time { return nil }

// gateIDs gives every notification the same id: a notice is stored under the id the gate chooses, so this id is never used for one.
type gateIDs struct{}

func (gateIDs) NewID() string { return "note-1" }

// gateFixture is a gate on the fakes. ran counts the runs of the action it is asked to run.
type gateFixture struct {
	approvals *gateApprovals
	notes     *gateNotes
	gate      *application.ToolGate
	ran       int
}

func newGateFixture(approvals *gateApprovals, notes *gateNotes) *gateFixture {
	notify := application.NewNotify(application.NotifyDeps{Notifications: notes, Bots: gateBots{}, Clock: gateClock{}, IDs: gateIDs{}})
	return &gateFixture{approvals: approvals, notes: notes, gate: application.NewToolGate(approvals, notify)}
}

func (f *gateFixture) run(ctx context.Context) (string, error) {
	return f.gate.Run(ctx, outbound.ToolCall{BotID: "bot1", Scope: "integrations:github.create_issue:owner/repo", Summary: "Create issue", Arguments: []byte("{}")},
		func(context.Context) (string, error) {
			f.ran++
			return "done", nil
		})
}

// pendingFor is the answer of a gate whose call waits for request id.
func pendingFor(id string) error { return &berrors.ApprovalPendingError{RequestID: id} }

// An allowed call runs and notifies nothing.
func TestToolGateRunsAllowedActionWithoutNotifying(t *testing.T) {
	f := newGateFixture(&gateApprovals{}, &gateNotes{})
	out, err := f.run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "done", out)
	assert.Equal(t, 1, f.ran)
	assert.Empty(t, f.notes.saved)
}

// A pending call is not run, and the user is notified once, however many calls wait for the same request.
func TestToolGateKeepsPendingActionAndNotifiesOnce(t *testing.T) {
	f := newGateFixture(&gateApprovals{authErr: pendingFor("r1")}, &gateNotes{})
	ctx := context.Background()
	for range 3 {
		_, err := f.run(ctx)
		require.ErrorIs(t, err, berrors.ErrApprovalPending)
		assert.Contains(t, err.Error(), "r1")
	}
	assert.Equal(t, 0, f.ran)
	require.Len(t, f.notes.saved, 1)
	for _, note := range f.notes.saved {
		assert.Contains(t, note.Body(), "r1")
	}
}

// A notice that the store does not save, because the write fails, is reported as a failed write. It is not "bot not found", and the
// action still does not run.
func TestToolGateReportsNotifyFailureAsAFailedWriteAndKeepsActionPending(t *testing.T) {
	boom := errors.New("disk full")
	f := newGateFixture(&gateApprovals{authErr: pendingFor("r1")}, &gateNotes{saveErr: boom})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	require.ErrorIs(t, err, boom, "the notification failure is not swallowed")
	assert.NotErrorIs(t, err, berrors.ErrBotNotFound)
	assert.Equal(t, 0, f.ran)
}

// A notice whose save failed is saved by the next call, so a failed or interrupted announcement is never lost: nothing is marked
// as announced before it is saved.
func TestToolGateSavesTheNoticeOnTheNextCallAfterAFailedSave(t *testing.T) {
	notes := &gateNotes{saveErr: errors.New("disk full")}
	f := newGateFixture(&gateApprovals{authErr: pendingFor("r1")}, notes)
	ctx := context.Background()
	_, err := f.run(ctx)
	require.Error(t, err)

	notes.saveErr = nil
	_, err = f.run(ctx)
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Len(t, notes.saved, 1, "the notice is saved once the store accepts it")
}

// The audit failure of a pending call is returned with the pending request, not dropped.
func TestToolGateKeepsTheAuditFailureOfAPendingCall(t *testing.T) {
	audit := errors.New("record audit event: sink down")
	f := newGateFixture(&gateApprovals{authErr: errors.Join(pendingFor("r1"), audit)}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.ErrorContains(t, err, "sink down")
}

// A refused call is reported as refused, with the audit failure it had, runs nothing and notifies nothing.
func TestToolGateReportsDeniedWithoutRunning(t *testing.T) {
	audit := errors.New("record audit event: sink down")
	f := newGateFixture(&gateApprovals{authErr: errors.Join(berrors.ErrApprovalDenied, audit)}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalDenied)
	assert.ErrorContains(t, err, "sink down")
	assert.Equal(t, 0, f.ran)
	assert.Empty(t, f.notes.saved)
}

// A permission that cannot be checked runs nothing and notifies nothing.
func TestToolGateFailsClosedWhenTheCheckFails(t *testing.T) {
	boom := errors.New("store down")
	f := newGateFixture(&gateApprovals{authErr: boom}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, boom)
	assert.Equal(t, 0, f.ran)
	assert.Empty(t, f.notes.saved)
}
