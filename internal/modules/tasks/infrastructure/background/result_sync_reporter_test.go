package background

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The reporter logs each cause once per interval: a repeat inside the interval is silent, a new cause is logged at once, and
// a cause logged again after the interval is logged again.
func TestResultSyncReporterLogsEachCauseOncePerInterval(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	now := start
	reporter := newResultSyncReporter(10*time.Minute, func() time.Time { return now })
	stuck := errors.Join(errors.New("tarea 1: store down"), errors.New("listar: store down"))

	assert.Equal(t, []string{"tarea 1: store down", "listar: store down"}, reporter.causesToLog(stuck), "the first pass logs both causes")

	now = start.Add(30 * time.Second)
	assert.Empty(t, reporter.causesToLog(stuck), "the same causes within the interval are not logged again")

	now = start.Add(time.Minute)
	assert.Equal(t, []string{"tarea 2: new"}, reporter.causesToLog(errors.Join(stuck, errors.New("tarea 2: new"))), "only a new cause is logged")

	now = start.Add(10 * time.Minute)
	assert.Equal(t, []string{"tarea 1: store down", "listar: store down"}, reporter.causesToLog(stuck), "a cause is logged again once the interval has passed")
	assert.Nil(t, reporter.causesToLog(nil), "no failure, nothing to log")
}

// A pass that completes without error is a recovery: the causes it forgets are logged again if they recur, even inside the
// interval. Otherwise a recurrence right after a recovery would be silent.
func TestResultSyncReporterLogsARecurrenceAfterARecovery(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	now := start
	reporter := newResultSyncReporter(10*time.Minute, func() time.Time { return now })
	stuck := errors.New("tarea 1: store down")

	assert.Equal(t, []string{"tarea 1: store down"}, reporter.causesToLog(stuck), "the first failure is logged")

	now = start.Add(time.Minute)
	logResultSyncOutcome(reporter, 0, nil)

	now = start.Add(2 * time.Minute)
	assert.Equal(t, []string{"tarea 1: store down"}, reporter.causesToLog(stuck), "the same cause after a recovery is logged again, inside the interval")
}
