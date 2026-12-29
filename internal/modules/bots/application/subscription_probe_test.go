package application_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// probeLogins is a CLI whose status answer each test sets per kind. It counts the probes of each kind.
type probeLogins struct {
	mu     sync.Mutex
	calls  map[models.ProviderKind]int
	answer func(ctx context.Context, kind models.ProviderKind) (bool, error)
}

func newProbeLogins(answer func(ctx context.Context, kind models.ProviderKind) (bool, error)) *probeLogins {
	return &probeLogins{calls: map[models.ProviderKind]int{}, answer: answer}
}

func (p *probeLogins) Probe(ctx context.Context, kind models.ProviderKind) (bool, error) {
	p.mu.Lock()
	p.calls[kind]++
	p.mu.Unlock()
	return p.answer(ctx, kind)
}

func (p *probeLogins) probes(kind models.ProviderKind) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[kind]
}

func (p *probeLogins) Start(context.Context, models.ProviderKind) error { return nil }

func (p *probeLogins) Pending(models.ProviderKind) outbound.LoginSnapshot {
	return outbound.LoginSnapshot{}
}

func (p *probeLogins) Cancel(models.ProviderKind) error { return berrors.ErrLoginNotPending }

func (p *probeLogins) SubmitCode(models.ProviderKind, string) error {
	return berrors.ErrLoginNotPending
}

// TestScreenProbesEachKindOnce: several providers of one kind share one status probe, and the kinds are read together.
func TestScreenProbesEachKindOnce(t *testing.T) {
	repo := newFakeRepo()
	logins := newProbeLogins(func(context.Context, models.ProviderKind) (bool, error) { return true, nil })
	status := application.NewSubscriptionStatus(repo, logins)

	sessions := status.ExecuteKinds(context.Background(), []models.ProviderKind{models.KindClaudeCode, models.KindClaudeCode})

	assert.Equal(t, 1, logins.probes(models.KindClaudeCode), "one probe for the kind, however many providers it has")
	assert.Equal(t, models.SubscriptionConnected, sessions[models.KindClaudeCode].Session.State)
	assert.NoError(t, sessions[models.KindClaudeCode].Err)
}

// TestKindsAreProbedConcurrently: the probes of two kinds run at the same time. Each one waits for the other to start; run
// one after the other, the first would wait out the test's own limit and fail.
func TestKindsAreProbedConcurrently(t *testing.T) {
	repo := newFakeRepo()
	var started atomic.Int32
	both := make(chan struct{})
	logins := newProbeLogins(func(_ context.Context, _ models.ProviderKind) (bool, error) {
		if started.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
			return true, nil
		case <-time.After(2 * time.Second):
			return false, errors.New("the probes ran one after the other")
		}
	})
	status := application.NewSubscriptionStatus(repo, logins)

	sessions := status.ExecuteKinds(context.Background(), []models.ProviderKind{models.KindClaudeCode, models.KindCodex})

	for _, kind := range []models.ProviderKind{models.KindClaudeCode, models.KindCodex} {
		assert.NoError(t, sessions[kind].Err, "%s", kind)
		assert.Equal(t, models.SubscriptionConnected, sessions[kind].Session.State, "%s", kind)
	}
}

// TestASlowCLIDoesNotStallTheOthers: a CLI that never answers is ended at the screen's bound and shown as failed with the
// reason; the other kind keeps its answer, and the whole read returns within the bound.
func TestASlowCLIDoesNotStallTheOthers(t *testing.T) {
	repo := newFakeRepo()
	logins := newProbeLogins(func(ctx context.Context, kind models.ProviderKind) (bool, error) {
		if kind == models.KindClaudeCode {
			<-ctx.Done()
			return false, ctx.Err()
		}
		return true, nil
	})
	status := application.NewSubscriptionStatus(repo, logins)
	started := time.Now()

	sessions := status.ExecuteKinds(context.Background(), []models.ProviderKind{models.KindClaudeCode, models.KindCodex})

	assert.Less(t, time.Since(started), application.SessionBound+2*time.Second, "the screen waits at most the bound")
	assert.Equal(t, models.SubscriptionConnected, sessions[models.KindCodex].Session.State, "the fast CLI keeps its answer")
	assert.Equal(t, models.SubscriptionFailed, sessions[models.KindClaudeCode].Session.State)
	require.Error(t, sessions[models.KindClaudeCode].Err, "the slow CLI says why it is failed")
	assert.Contains(t, sessions[models.KindClaudeCode].Err.Error(), "did not answer")
}

// TestAStatusThatCannotBeReadIsAStateOfItsKind: an unreadable status is the failed state of its kind, not an error of the read.
func TestAStatusThatCannotBeReadIsAStateOfItsKind(t *testing.T) {
	repo := newFakeRepo()
	logins := newProbeLogins(func(context.Context, models.ProviderKind) (bool, error) {
		return false, berrors.ErrSessionUnreadable
	})
	status := application.NewSubscriptionStatus(repo, logins)

	sessions := status.ExecuteKinds(context.Background(), []models.ProviderKind{models.KindCodex})

	assert.NoError(t, sessions[models.KindCodex].Err)
	assert.Equal(t, models.SubscriptionFailed, sessions[models.KindCodex].Session.State)
}
