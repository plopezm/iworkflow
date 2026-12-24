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

// gateApprovals answers Authorize with authErr, and the notice claims with claimed and claimErr.
type gateApprovals struct {
	authErr  error
	claimed  bool
	claimErr error
	claims   int
	released []string
}

func (a *gateApprovals) Authorize(context.Context, outbound.ToolCall) error { return a.authErr }

func (a *gateApprovals) ClaimNotice(context.Context, string) (bool, error) {
	a.claims++
	return a.claimed, a.claimErr
}

func (a *gateApprovals) ReleaseNotice(_ context.Context, id string) error {
	a.released = append(a.released, id)
	return nil
}

// gateNotes keeps the saved notifications; saveErr makes every save fail.
type gateNotes struct {
	saved   []models.Notification
	saveErr error
}

func (n *gateNotes) SaveNotification(_ context.Context, note models.Notification) error {
	if n.saveErr != nil {
		return n.saveErr
	}
	n.saved = append(n.saved, note)
	return nil
}

func (n *gateNotes) ListNotifications(context.Context, string, int) ([]models.Notification, error) {
	return n.saved, nil
}

// gateBots knows every bot.
type gateBots struct{ outbound.BotRepository }

func (gateBots) GetBot(context.Context, string) (models.Bot, error) { return models.Bot{}, nil }

type gateClock struct{}

func (gateClock) Now() time.Time                       { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }
func (gateClock) After(time.Duration) <-chan time.Time { return nil }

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

// An allowed call runs and notifies nothing.
func TestToolGateRunsAllowedActionWithoutNotifying(t *testing.T) {
	f := newGateFixture(&gateApprovals{}, &gateNotes{})
	out, err := f.run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "done", out)
	assert.Equal(t, 1, f.ran)
	assert.Empty(t, f.notes.saved)
}

// A pending call is not run, and the user is notified once: the notice is claimed before it is saved.
func TestToolGateKeepsPendingActionAndNotifiesOnce(t *testing.T) {
	f := newGateFixture(&gateApprovals{authErr: &berrors.ApprovalPendingError{RequestID: "r1"}, claimed: true}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Contains(t, err.Error(), "r1")
	assert.Equal(t, 0, f.ran)
	require.Len(t, f.notes.saved, 1)
	assert.Contains(t, f.notes.saved[0].Body(), "r1")
	assert.Empty(t, f.approvals.released)
}

// When another call already claimed the notice of the request, nothing is notified again; the call is still pending.
func TestToolGateDoesNotNotifyAgainWhenTheNoticeWasClaimed(t *testing.T) {
	f := newGateFixture(&gateApprovals{authErr: &berrors.ApprovalPendingError{RequestID: "r1"}, claimed: false}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Equal(t, 0, f.ran)
	assert.Empty(t, f.notes.saved)
}

// A notification that cannot be saved is reported, the claim is released so the next call notifies again, and the action
// still does not run.
func TestToolGateReportsNotifyFailureAndKeepsActionPending(t *testing.T) {
	boom := errors.New("disk full")
	f := newGateFixture(&gateApprovals{authErr: &berrors.ApprovalPendingError{RequestID: "r1"}, claimed: true}, &gateNotes{saveErr: boom})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	require.ErrorIs(t, err, boom, "the notification failure is not swallowed")
	assert.Equal(t, 0, f.ran)
	assert.Equal(t, []string{"r1"}, f.approvals.released)
}

// A refused call is reported as refused, runs nothing and notifies nothing.
func TestToolGateReportsDeniedWithoutRunning(t *testing.T) {
	f := newGateFixture(&gateApprovals{authErr: berrors.ErrApprovalDenied}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, berrors.ErrApprovalDenied)
	assert.Equal(t, 0, f.ran)
	assert.Empty(t, f.notes.saved)
	assert.Equal(t, 0, f.approvals.claims)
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

// A notice that cannot be claimed runs nothing and notifies nothing; the error reaches the caller.
func TestToolGateFailsClosedWhenTheNoticeCannotBeClaimed(t *testing.T) {
	boom := errors.New("write failed")
	f := newGateFixture(&gateApprovals{authErr: &berrors.ApprovalPendingError{RequestID: "r1"}, claimErr: boom}, &gateNotes{})
	_, err := f.run(context.Background())
	require.ErrorIs(t, err, boom)
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Equal(t, 0, f.ran)
	assert.Empty(t, f.notes.saved)
}
