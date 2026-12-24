package bots_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// scheduleNow is the instant the schedule phrases are read against: Wednesday 23 December 2026, 10:00 in Madrid.
func scheduleNow(t *testing.T) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	require.NoError(t, err)
	return time.Date(2026, 12, 23, 10, 0, 0, 0, loc)
}

func TestParseWhenReadsRecurringPhrasesInSpanishAndEnglish(t *testing.T) {
	now := scheduleNow(t)
	cases := map[string]string{
		"cada día a las 9:00":      "0 9 * * *",
		"todos los días a las 21":  "0 21 * * *",
		"diariamente a las 7":      "0 7 * * *",
		"every day at 9am":         "0 9 * * *",
		"every day at 9:30 pm":     "30 21 * * *",
		"cada lunes a las 8:15":    "15 8 * * 1",
		"every friday at 17:00":    "0 17 * * 5",
		"entre semana a las 7":     "0 7 * * 1-5",
		"cada 15 minutos":          "*/15 * * * *",
		"every 2 hours":            "0 */2 * * *",
		"cada hora":                "0 * * * *",
		"0 9 * * 1-5":              "0 9 * * 1-5",
		"  Cada   Domingo a las 0": "0 0 * * 0",
	}
	for text, want := range cases {
		t.Run(text, func(t *testing.T) {
			when, err := models.ParseWhen(text, now)
			require.NoError(t, err)
			assert.Equal(t, models.ScheduleRecurring, when.Kind)
			assert.Equal(t, want, when.Cron)
			assert.NotEmpty(t, when.Summary, "the summary tells the user what was understood")
		})
	}
}

func TestParseWhenReadsOneShotPhrases(t *testing.T) {
	now := scheduleNow(t)
	madrid := now.Location()
	cases := map[string]time.Time{
		"en 10 minutos":     now.Add(10 * time.Minute),
		"in 2 hours":        now.Add(2 * time.Hour),
		"mañana a las 9:00": time.Date(2026, 12, 24, 9, 0, 0, 0, madrid),
		"tomorrow at 8am":   time.Date(2026, 12, 24, 8, 0, 0, 0, madrid),
		"hoy a las 18:00":   time.Date(2026, 12, 23, 18, 0, 0, 0, madrid),
		"a las 23:30":       time.Date(2026, 12, 23, 23, 30, 0, 0, madrid),
		"a las 9":           time.Date(2026, 12, 24, 9, 0, 0, 0, madrid),
		"2026-12-25 10:00":  time.Date(2026, 12, 25, 10, 0, 0, 0, madrid),
		"en 1 hora":         now.Add(time.Hour),
	}
	for text, want := range cases {
		t.Run(text, func(t *testing.T) {
			when, err := models.ParseWhen(text, now)
			require.NoError(t, err)
			assert.Equal(t, models.ScheduleOnce, when.Kind)
			assert.True(t, when.RunAt.Equal(want), "got %s, want %s", when.RunAt, want)
			assert.Empty(t, when.Cron)
		})
	}
}

func TestParseWhenRefusesWhatItCannotRead(t *testing.T) {
	now := scheduleNow(t)
	cases := []string{
		"nunca",
		"cada 90 minutos", // minutes beyond 59 are not a clock interval; say hours
		"cada 0 minutos",
		"every 0 hours",
		"hoy a las 9",       // already past today
		"2026-12-20 10:00",  // a date in the past
		"0 9 * * 1-5 extra", // six fields is not a cron expression
		"a las 25:00",
		"",
	}
	for _, text := range cases {
		t.Run(text, func(t *testing.T) {
			_, err := models.ParseWhen(text, now)
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSchedule)
		})
	}
}
