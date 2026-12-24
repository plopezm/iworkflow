package guard_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// toggleAuditor records through inner until down is set, then refuses every event.
type toggleAuditor struct {
	inner guard.Auditor
	down  *atomic.Bool
}

func (a toggleAuditor) Record(ctx context.Context, event guard.Event) error {
	if a.down.Load() {
		return errors.New("audit sink down")
	}
	return a.inner.Record(ctx, event)
}

// A decision takes no effect unless its audit record is written. While the record fails, the request stays open, no
// grant appears, and the same decision can be given again once the trail works.
func TestDecisionWithoutItsAuditRecordTakesNoEffectMemory(t *testing.T) {
	decisions := []struct {
		name     string
		decision guard.Decision
		allowed  bool
	}{
		{"allow once", guard.DecisionAllowOnce, true},
		{"allow always", guard.DecisionAllowAlways, true},
		{"deny", guard.DecisionDeny, false},
	}
	for _, tc := range decisions {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			var down atomic.Bool
			g, err := guard.NewGuard(guard.Config{
				Roots:   func(context.Context, string) (string, error) { return f.root, nil },
				Store:   f.store,
				Auditor: toggleAuditor{inner: f.audit, down: &down},
				Clock:   fixedClock{},
			})
			require.NoError(t, err)
			req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}
			id := pendingIDOf(t, g.Authorize(ctx, req))

			down.Store(true)
			require.Error(t, g.Resolve(ctx, id, tc.decision, "pablo"), "the decision is refused when its record fails")
			down.Store(false)

			err = g.Authorize(ctx, req)
			require.Equal(t, id, pendingIDOf(t, err), "the request is still open and asks again")
			require.NoError(t, g.Resolve(ctx, id, tc.decision, "pablo"), "the decision can be given again")

			err = g.Authorize(ctx, req)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, guard.ErrDenied)
			}
		})
	}
}
