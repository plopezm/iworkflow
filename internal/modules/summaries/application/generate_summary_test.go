package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

func at(value string) time.Time {
	parsed, err := time.Parse("2006-01-02 15:04", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func newRange(t *testing.T, from string, to string) models.Range {
	t.Helper()
	rng, err := models.NewRange(at(from+" 00:00"), at(to+" 00:00"))
	require.NoError(t, err)
	return rng
}

func sampleSource() *fakeSource {
	return &fakeSource{
		tasks: []outbound.TaskInfo{
			{ID: "a", Title: "Add login", Prompt: "Make a login", Status: "merged", UpdatedAt: at("2026-12-02 10:00"), Dir: "/wt/a"},
			{ID: "b", Title: "Refactor", Prompt: "Move code", Status: "running", UpdatedAt: at("2026-12-07 23:30"), Dir: "/wt/b"},
			{ID: "c", Title: "Too old", Prompt: "Old", Status: "merged", UpdatedAt: at("2026-11-20 10:00"), Dir: "/wt/c"},
			{ID: "d", Title: "Idea", Prompt: "Later", Status: "backlog", UpdatedAt: at("2026-12-03 10:00")},
			{ID: "e", Title: "Dropped", Prompt: "No", Status: "discarded", UpdatedAt: at("2026-12-03 10:00")},
		},
		changes: map[string]string{"a": "feat: login form\n 3 files changed"},
	}
}

func TestListCandidatesGroupsByStatusWithinTheRange(t *testing.T) {
	list := application.NewListCandidates(sampleSource())

	got, err := list.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	require.Len(t, got.Done, 1)
	assert.Equal(t, "a", got.Done[0].ID)
	require.Len(t, got.InProgress, 1)
	assert.Equal(t, "b", got.InProgress[0].ID, "the last day counts until 23:59")
}

func TestGenerateSummaryBuildsAndStoresTheMarkdown(t *testing.T) {
	explainer := &fakeExplainer{answer: "Adds the login form."}
	links := &fakeLinks{links: map[string]outbound.Link{"a": {Label: "PROJ-1", URL: "https://jira.example/PROJ-1"}}}
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), links, explainer, store, &fakeKeyPoints{})

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	assert.Equal(t, "summary-2026-12-01_2026-12-07.md", result.Name)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "[PROJ-1](https://jira.example/PROJ-1)")
	assert.Contains(t, saved, "Adds the login form.")
	assert.Contains(t, saved, "### Add login")
	assert.Contains(t, saved, "### Refactor")
	assert.NotContains(t, saved, "Too old")
	assert.NotContains(t, saved, "Idea")
	require.Len(t, explainer.prompts, 2)
	assert.Equal(t, []string{"/wt/a", "/wt/b"}, explainer.dirs)
	assert.Contains(t, explainer.prompts[0], "Make a login")
	assert.Contains(t, explainer.prompts[0], "feat: login form")
}

func TestGenerateSummaryKeepsGoingWhenAnExplanationFails(t *testing.T) {
	explainer := &fakeExplainer{err: errors.New("agent down")}
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, explainer, store, &fakeKeyPoints{})

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "Make a login", "the fallback is the original request")
	assert.Contains(t, saved, "Move code")
}

func TestGenerateSummaryOmitsTheLinkWhenTheLookupFails(t *testing.T) {
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{err: errors.New("offline")}, &fakeExplainer{answer: "ok"}, store, &fakeKeyPoints{})

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	assert.NotContains(t, string(store.files[result.Name]), "](")
}

func TestGenerateSummaryFailsWhenTheFileCannotBeSaved(t *testing.T) {
	store := &fakeStore{err: errors.New("disk full")}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeExplainer{answer: "ok"}, store, &fakeKeyPoints{})

	_, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "disk full")
}
