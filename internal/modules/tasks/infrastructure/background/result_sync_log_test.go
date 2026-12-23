package background_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// warningRecorder keeps the messages logged at warning level, so a test can count them.
type warningRecorder struct {
	mu       sync.Mutex
	warnings []string
}

func (r *warningRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r *warningRecorder) Handle(_ context.Context, record slog.Record) error {
	if record.Level != slog.LevelWarn {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, record.Message)
	return nil
}

func (r *warningRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *warningRecorder) WithGroup(string) slog.Handler { return r }

func (r *warningRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.warnings)
}

// stuckSyncer fails every pass with the same two causes, as a store that stays down does, and stops the loop after limit passes.
type stuckSyncer struct {
	calls  atomic.Int32
	limit  int32
	cancel context.CancelFunc
}

func (s *stuckSyncer) Execute(context.Context) (int, error) {
	if s.calls.Add(1) >= s.limit {
		s.cancel()
	}
	return 0, errors.Join(
		errors.New("tarea 1: the store is down"),
		errors.New("listar los resultados pendientes: the store is down"),
	)
}

// A failure that persists over many passes is logged once per cause, not on every pass: the loop would otherwise flood the
// log with the same warnings every tick.
func TestResultSyncLoopLogsAPersistentFailureOncePerCause(t *testing.T) {
	recorder := &warningRecorder{}
	previous := slog.Default()
	slog.SetDefault(slog.New(recorder))
	t.Cleanup(func() { slog.SetDefault(previous) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	syncer := &stuckSyncer{limit: 6, cancel: cancel}

	require.NoError(t, background.RunResultSyncLoop(ctx, syncer, time.Millisecond))

	assert.GreaterOrEqual(t, syncer.calls.Load(), int32(6), "the loop ran several passes")
	assert.Equal(t, 2, recorder.count(), "each cause of the persistent failure is logged once within the interval")
}
