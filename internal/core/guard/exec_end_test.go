package guard_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// endContextAuditor records, for each event, whether the context it was recorded with was already done and whether it
// had a deadline. The run end must be written with a bounded context that is not cancelled by the run's own cancellation.
type endContextAuditor struct {
	inner guard.Auditor
	mu    sync.Mutex
	ends  []endContext
}

type endContext struct {
	outcome     guard.Outcome
	done        bool
	hasDeadline bool
}

func (a *endContextAuditor) Record(ctx context.Context, event guard.Event) error {
	a.mu.Lock()
	a.ends = append(a.ends, endContext{outcome: event.Outcome, done: ctx.Err() != nil, hasDeadline: hasDeadline(ctx)})
	a.mu.Unlock()
	return a.inner.Record(ctx, event)
}

func hasDeadline(ctx context.Context) bool {
	_, ok := ctx.Deadline()
	return ok
}

// A run whose context is cancelled still gets its end record, written on a context that is not cancelled but has a
// deadline, so a stuck audit sink cannot hold the run forever.
func TestRunEndIsRecordedEvenWhenTheRunContextIsCancelled(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "sleep 30")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	auditor := &endContextAuditor{inner: fx.audit}
	ex := buildExecutor(t, fx.g, auditor)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := time.AfterFunc(200*time.Millisecond, cancel)
	defer stop.Stop()

	_, err := ex.Run(ctx, spec)
	require.Error(t, err, "the cancelled run reports the cancellation")

	auditor.mu.Lock()
	defer auditor.mu.Unlock()
	// The last event is the run's end: a cancelled run ends with an error outcome.
	require.GreaterOrEqual(t, len(auditor.ends), 2, "the run start and end are recorded")
	end := auditor.ends[len(auditor.ends)-1]
	assert.Equal(t, guard.OutcomeError, end.outcome, "the cancelled run ends with an error outcome")
	assert.False(t, end.done, "the end record is written on a context that is not cancelled")
	assert.True(t, end.hasDeadline, "the end record is bounded by a deadline")
	events := fx.audit.Events()
	require.NotEmpty(t, events)
	assert.Equal(t, guard.OutcomeError, events[len(events)-1].Outcome, "and it is stored")
}
