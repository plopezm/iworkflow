package bots_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
)

// S5: the autumn clock change does not pause an interval schedule.
func TestIntervalSchedulesKeepTheirPaceWhenTheClocksGoBack(t *testing.T) {
	for expression, every := range map[string]time.Duration{
		"* * * * *": time.Minute, "*/15 * * * *": 15 * time.Minute, "0 * * * *": time.Hour,
	} {
		t.Run(expression, func(t *testing.T) {
			schedule, err := cronparser.New().Parse(expression, madrid(t))
			require.NoError(t, err)
			at := time.Date(2026, 10, 24, 23, 0, 0, 0, time.UTC).In(madrid(t))
			end := at.Add(4 * time.Hour)
			for at.Before(end) {
				next := schedule.Next(at)
				require.True(t, next.After(at))
				assert.LessOrEqual(t, next.Sub(at), every, "gap after %s", at)
				at = next
			}
		})
	}
}
