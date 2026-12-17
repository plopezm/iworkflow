package models_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/domain/models"
)

func day(value string) time.Time {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func TestNewRange(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		to      string
		wantErr error
	}{
		{name: "same day is valid", from: "2026-12-01", to: "2026-12-01"},
		{name: "ordered days are valid", from: "2026-12-01", to: "2026-12-07"},
		{name: "reversed days are rejected", from: "2026-12-07", to: "2026-12-01", wantErr: models.ErrInvalidRange},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := models.NewRange(day(tc.from), day(tc.to))
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestRangeContainsIsInclusiveOfBothDays(t *testing.T) {
	rng, err := models.NewRange(day("2026-12-01"), day("2026-12-03"))
	require.NoError(t, err)

	assert.True(t, rng.Contains(day("2026-12-01")), "first day at 00:00")
	assert.True(t, rng.Contains(day("2026-12-03").Add(23*time.Hour+59*time.Minute)), "last day at 23:59")
	assert.False(t, rng.Contains(day("2026-11-30").Add(23*time.Hour+59*time.Minute)), "the day before")
	assert.False(t, rng.Contains(day("2026-12-04")), "the day after")
}

func TestSectionOf(t *testing.T) {
	tests := []struct {
		status string
		want   models.Section
		ok     bool
	}{
		{"merged", models.SectionDone, true},
		{"running", models.SectionInProgress, true},
		{"idle", models.SectionInProgress, true},
		{"awaiting_review", models.SectionInProgress, true},
		{"conflict", models.SectionInProgress, true},
		{"failed", models.SectionInProgress, true},
		{"interrupted", models.SectionInProgress, true},
		{"rate_limited", models.SectionInProgress, true},
		{"starting", models.SectionInProgress, true},
		{"finishing", models.SectionInProgress, true},
		{"backlog", 0, false},
		{"discarded", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			got, ok := models.SectionOf(tc.status)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.want, got)
			}
		})
	}
}

func TestRenderMarkdown(t *testing.T) {
	rng, err := models.NewRange(day("2026-12-01"), day("2026-12-07"))
	require.NoError(t, err)
	doc := models.Document{
		Range: rng,
		Done: []models.Entry{
			{Title: "Add login", Workspace: "Web", Finished: day("2026-12-03"), Request: "Add a login form.", Solution: "The form was added.", LinkLabel: "PROJ-1", LinkURL: "https://jira.example/PROJ-1"},
			{Title: "Fix typo", Workspace: "Web", Finished: day("2026-12-05"), Request: "Fix a typo.", Solution: "The typo is fixed.", LinkLabel: "MR", LinkURL: "https://git.example/mr/2"},
		},
		InProgress: []models.Entry{
			{Title: "Refactor", Workspace: "Web", Request: "Move code."},
		},
	}

	got := models.RenderMarkdown(doc)

	assert.Contains(t, got, "2026-12-01")
	assert.Contains(t, got, "2026-12-07")
	assert.Contains(t, got, "## Web\n")
	assert.Contains(t, got, "### Add login\n\nFinished: 2026-12-03\n")
	assert.Contains(t, got, "### Refactor\n\nStatus: In progress\n")
	assert.Contains(t, got, "[PROJ-1](https://jira.example/PROJ-1)")
	assert.Contains(t, got, "[MR](https://git.example/mr/2)")
	assert.Contains(t, got, "Request: Add a login form.\n\nSolution: The form was added.\n")
	assert.Contains(t, got, "Request: Move code.\n\n_Solution not available._\n")
	assert.Less(t, strings.Index(got, "### Fix typo"), strings.Index(got, "### Refactor"), "finished tasks come first")
	refactor := got[strings.Index(got, "### Refactor"):]
	assert.NotContains(t, refactor, "](", "an entry without link renders no link")
}

func TestRenderMarkdownGroupsByWorkspaceSortedByName(t *testing.T) {
	rng, err := models.NewRange(day("2026-12-01"), day("2026-12-07"))
	require.NoError(t, err)
	doc := models.Document{
		Range: rng,
		Done: []models.Entry{
			{Title: "One", Workspace: "zeta", Finished: day("2026-12-02")},
			{Title: "Two", Finished: day("2026-12-02")},
			{Title: "Three", Workspace: "Alpha", Finished: day("2026-12-02")},
		},
		InProgress: []models.Entry{{Title: "Four", Workspace: "zeta"}},
	}

	got := models.RenderMarkdown(doc)

	alpha, zeta, none := strings.Index(got, "## Alpha"), strings.Index(got, "## zeta"), strings.Index(got, "## No workspace")
	assert.True(t, alpha >= 0 && alpha < zeta && zeta < none, "sorted by name, tasks without workspace last")
	assert.Equal(t, 1, strings.Count(got, "## zeta"))
	assert.Less(t, strings.Index(got, "### One"), strings.Index(got, "### Four"))
}

func TestRenderMarkdownEmptySections(t *testing.T) {
	rng, err := models.NewRange(day("2026-12-01"), day("2026-12-01"))
	require.NoError(t, err)

	got := models.RenderMarkdown(models.Document{Range: rng})

	assert.Equal(t, 1, strings.Count(got, "_No tasks._"))
}

func TestWorkWeekGoesFromMondayToFriday(t *testing.T) {
	tests := map[string]struct{ day, from, to string }{
		"monday":    {"2026-12-14", "2026-12-14", "2026-12-18"},
		"wednesday": {"2026-12-16", "2026-12-14", "2026-12-18"},
		"friday":    {"2026-12-18", "2026-12-14", "2026-12-18"},
		"saturday":  {"2026-12-19", "2026-12-14", "2026-12-18"},
		"sunday":    {"2026-12-20", "2026-12-14", "2026-12-18"},
		"new year":  {"2027-01-01", "2026-12-28", "2027-01-01"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			day, err := time.Parse("2006-01-02", tc.day)
			require.NoError(t, err)

			week := models.WorkWeek(day.Add(15 * time.Hour))

			assert.Equal(t, tc.from, week.From().Format("2006-01-02"))
			assert.Equal(t, tc.to, week.To().Format("2006-01-02"))
		})
	}
}
