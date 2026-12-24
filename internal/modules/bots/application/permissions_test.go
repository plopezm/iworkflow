package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// permBook is a PermissionBook that keeps what the use cases record.
type permBook struct {
	open      []outbound.PermissionRequest
	decided   []outbound.PermissionRequest
	grants    []outbound.PermissionGrant
	decisions []string
	revoked   []string
	decideErr error
	revokeErr error
}

func (b *permBook) ListOpenRequests(context.Context, int) ([]outbound.PermissionRequest, error) {
	return b.open, nil
}

func (b *permBook) ListDecidedRequests(context.Context, int) ([]outbound.PermissionRequest, error) {
	return b.decided, nil
}

func (b *permBook) ListGrants(context.Context, int) ([]outbound.PermissionGrant, error) {
	return b.grants, nil
}

func (b *permBook) Decide(_ context.Context, id string, decision outbound.PermissionDecision, decidedBy string) error {
	b.decisions = append(b.decisions, id+"="+string(decision)+"@"+decidedBy)
	return b.decideErr
}

func (b *permBook) Revoke(_ context.Context, id string, decidedBy string) error {
	b.revoked = append(b.revoked, id+"@"+decidedBy)
	return b.revokeErr
}

// botsStub is a bot repository with fixed bots; the other methods are not used by these tests.
type botsStub struct {
	outbound.BotRepository
	bots map[string]models.Bot
}

func (s botsStub) ListBots(context.Context) ([]models.Bot, error) {
	out := make([]models.Bot, 0, len(s.bots))
	for _, bot := range s.bots {
		out = append(out, bot)
	}
	return out, nil
}

func (s botsStub) GetBot(_ context.Context, id string) (models.Bot, error) {
	bot, ok := s.bots[id]
	if !ok {
		return models.Bot{}, berrors.ErrBotNotFound
	}
	return bot, nil
}

// The permissions screen shows the open requests, the decided ones and the grants, with the names of the bots they belong to.
func TestListPermissionsShowsRequestsGrantsAndBotNames(t *testing.T) {
	book := &permBook{
		open:    []outbound.PermissionRequest{{ID: "r1", Actor: "bot1", Action: "write", Target: "/etc/hosts"}},
		decided: []outbound.PermissionRequest{{ID: "r0", Actor: "bot1", Decision: outbound.DecisionDeny, DecidedBy: "user"}},
		grants:  []outbound.PermissionGrant{{ID: "g1", Actor: "bot1", Action: "read", Target: "/data/other", Once: true}},
	}
	bot, err := models.NewBot("bot1", models.BotSpec{Name: "Helper", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: t.TempDir()})
	require.NoError(t, err)
	list := application.NewListPermissions(book, botsStub{bots: map[string]models.Bot{"bot1": bot}})

	view, err := list.Execute(context.Background())
	require.NoError(t, err)
	assert.Equal(t, book.open, view.Open)
	assert.Equal(t, book.decided, view.Decided)
	assert.Equal(t, book.grants, view.Grants)
	assert.Equal(t, map[string]string{"bot1": "Helper"}, view.BotNames)
}

// The decision is recorded as the user's, and only the three decisions of the screen are accepted.
func TestDecidePermissionRecordsTheUsersDecision(t *testing.T) {
	ctx := context.Background()
	for _, decision := range []outbound.PermissionDecision{outbound.DecisionAllowOnce, outbound.DecisionAllowAlways, outbound.DecisionDeny} {
		book := &permBook{}
		require.NoError(t, application.NewDecidePermission(book).Execute(ctx, "r1", decision))
		assert.Equal(t, []string{"r1=" + string(decision) + "@" + application.DecidedByUser}, book.decisions)
	}
}

func TestDecidePermissionRefusesAnUnknownDecisionAndRecordsNothing(t *testing.T) {
	book := &permBook{}
	err := application.NewDecidePermission(book).Execute(context.Background(), "r1", outbound.PermissionDecision("allow_all"))
	assert.ErrorIs(t, err, berrors.ErrInvalidPermissionDecision)
	assert.Empty(t, book.decisions)
}

// A request that is gone or already decided is reported as such, never as a success.
func TestDecidePermissionReportsMissingAndDecidedRequests(t *testing.T) {
	ctx := context.Background()
	book := &permBook{decideErr: berrors.ErrPermissionNotFound}
	err := application.NewDecidePermission(book).Execute(ctx, "gone", outbound.DecisionDeny)
	assert.ErrorIs(t, err, berrors.ErrPermissionNotFound)

	book = &permBook{decideErr: berrors.ErrPermissionDecided}
	err = application.NewDecidePermission(book).Execute(ctx, "r1", outbound.DecisionDeny)
	assert.True(t, errors.Is(err, berrors.ErrPermissionDecided), "got %v", err)
}

// Revoking records the user as the one who revoked the grant, and an empty id is refused before the book is asked.
func TestRevokePermissionRecordsTheRevokerAndRefusesAnEmptyID(t *testing.T) {
	book := &permBook{}
	require.NoError(t, application.NewRevokePermission(book).Execute(context.Background(), "g1"))
	assert.Equal(t, []string{"g1@" + application.DecidedByUser}, book.revoked)

	book = &permBook{}
	assert.ErrorIs(t, application.NewRevokePermission(book).Execute(context.Background(), " "), berrors.ErrInvalidID)
	assert.Empty(t, book.revoked)

	book = &permBook{revokeErr: berrors.ErrGrantNotFound}
	assert.ErrorIs(t, application.NewRevokePermission(book).Execute(context.Background(), "g9"), berrors.ErrGrantNotFound)
}
