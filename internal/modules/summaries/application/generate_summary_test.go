package application_test

import (
	"context"
	"errors"
	"strings"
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
			{ID: "a", Title: "Add login", Prompt: "Make a login", Status: "merged", UpdatedAt: at("2026-12-02 10:00"), Workspace: "Alpha", Dir: "/wt/a"},
			{ID: "b", Title: "Refactor", Prompt: "Move code", Status: "running", UpdatedAt: at("2026-12-07 23:30"), Workspace: "Alpha", Dir: "/wt/b"},
			{ID: "c", Title: "Too old", Prompt: "Old", Status: "merged", UpdatedAt: at("2026-11-20 10:00"), Dir: "/wt/c"},
			{ID: "d", Title: "Idea", Prompt: "Later", Status: "backlog", UpdatedAt: at("2026-12-03 10:00")},
			{ID: "e", Title: "Dropped", Prompt: "No", Status: "discarded", UpdatedAt: at("2026-12-03 10:00")},
		},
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

func TestGenerateSummaryListsEachTaskWithItsRequestAndItsSolution(t *testing.T) {
	links := &fakeLinks{links: map[string]outbound.Link{"a": {Label: "PROJ-1", URL: "https://jira.example/PROJ-1"}}}
	store := &fakeStore{}
	agent := &fakeAgent{answers: map[string]string{
		"/wt/a": "REQUEST: Add a login form.\nSOLUTION: A login form was added.",
		"/wt/b": "REQUEST: Move the code.\nSOLUTION: The code was moved to its own package.",
	}}
	replies := &fakeReplies{texts: map[string][]string{"a": {"first", "I added the form"}}}
	generate := application.NewGenerateSummary(sampleSource(), links, &fakeSettings{enabled: true}, replies, agent, store)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	assert.Equal(t, "summary-2026-12-01_2026-12-07.md", result.Name)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "[PROJ-1](https://jira.example/PROJ-1)")
	assert.Contains(t, saved, "### Add login\n")
	assert.Contains(t, saved, "Request: Add a login form.\n\nSolution: A login form was added.\n")
	assert.Contains(t, saved, "Request: Move the code.\n\nSolution: The code was moved to its own package.\n")
	assert.Equal(t, 1, strings.Count(saved, "## Alpha\n"), "both tasks sit under their workspace")
	assert.Contains(t, saved, "### Add login\n\nFinished: 2026-12-02\n")
	assert.Contains(t, saved, "### Refactor\n\nStatus: In progress\n")
	assert.Less(t, strings.Index(saved, "### Add login"), strings.Index(saved, "### Refactor"))
	assert.NotContains(t, saved, "Too old")
	assert.NotContains(t, saved, "Idea")
	assert.Contains(t, agent.prompts["/wt/a"], "Make a login", "the agent gets the request of the task")
	assert.Contains(t, agent.prompts["/wt/a"], "I added the form", "the agent gets the messages of the task")
}

func TestGenerateSummaryFallsBackToTheRequestWhenTheAgentFails(t *testing.T) {
	store := &fakeStore{}
	agent := &fakeAgent{err: errors.New("no agent")}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, &fakeReplies{}, agent, store)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "Request: Make a login\n\n_Solution not available._")
	assert.Contains(t, saved, "Request: Move code\n\n_Solution not available._")
}

func TestGenerateSummaryFallsBackWhenTheAnswerHasNoBothFields(t *testing.T) {
	store := &fakeStore{}
	agent := &fakeAgent{answers: map[string]string{"/wt/a": "Just chatting", "/wt/b": "REQUEST: only this"}}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, &fakeReplies{}, agent, store)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	saved := string(store.files[result.Name])
	assert.Equal(t, 2, strings.Count(saved, "_Solution not available._"))
	assert.NotContains(t, saved, "Just chatting")
}

func TestGenerateSummaryFailsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, &fakeReplies{}, &fakeAgent{}, &fakeStore{})

	_, err := generate.Execute(ctx, newRange(t, "2026-12-01", "2026-12-07"))

	require.ErrorIs(t, err, context.Canceled)
}

func TestGenerateSummaryOmitsTheLinkWhenTheLookupFails(t *testing.T) {
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{err: errors.New("offline")}, &fakeSettings{enabled: true}, &fakeReplies{}, &fakeAgent{}, store)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	assert.NotContains(t, string(store.files[result.Name]), "](")
}

func TestGenerateSummaryFailsWhenTheFileCannotBeSaved(t *testing.T) {
	store := &fakeStore{err: errors.New("disk full")}
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, &fakeReplies{}, &fakeAgent{}, store)

	_, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "disk full")
}

func TestParseEntryAnswer(t *testing.T) {
	tests := map[string]struct {
		answer            string
		request, solution string
		ok                bool
	}{
		"two lines":           {answer: "REQUEST: a\nSOLUTION: b", request: "a", solution: "b", ok: true},
		"decorated and lower": {answer: "- **request:** a\n- solution: b", request: "a", solution: "b", ok: true},
		"continuation lines":  {answer: "REQUEST: a\nmore a\nSOLUTION: b\nmore b", request: "a more a", solution: "b more b", ok: true},
		"missing solution":    {answer: "REQUEST: a", ok: false},
		"empty":               {answer: "", ok: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			request, solution, ok := application.ParseEntryAnswer(tc.answer)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.request, request)
				assert.Equal(t, tc.solution, solution)
			}
		})
	}
}

func TestGenerateSummaryWithTheAgentOffListsOnlyTheRequestAndRunsNoAgent(t *testing.T) {
	tests := map[string]*fakeSettings{
		"off":        {enabled: false},
		"unreadable": {enabled: true, err: errors.New("locked")},
	}
	for name, settings := range tests {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			agent := &fakeAgent{answers: map[string]string{"/wt/a": "REQUEST: x\nSOLUTION: y"}}
			replies := &fakeReplies{texts: map[string][]string{"a": {"I did it"}}}
			generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, settings, replies, agent, store)

			result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

			require.NoError(t, err)
			saved := string(store.files[result.Name])
			assert.Contains(t, saved, "Request: Make a login")
			assert.Contains(t, saved, "Request: Move code")
			assert.NotContains(t, saved, "Solution")
			assert.Empty(t, agent.prompts, "no agent runs while the switch is off")
		})
	}
}

// The agent runs with the agent and model chosen for the summaries; an unreadable choice runs the default one.
func TestGenerateSummaryRunsTheAgentOfTheChoice(t *testing.T) {
	tests := map[string]struct {
		settings *fakeSettings
		want     outbound.AgentChoice
	}{
		"chosen": {
			settings: &fakeSettings{enabled: true, choice: outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}},
			want:     outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"},
		},
		"with effort": {
			settings: &fakeSettings{enabled: true, choice: outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"}},
			want:     outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"},
		},
		"unreadable": {
			settings: &fakeSettings{enabled: true, choice: outbound.AgentChoice{Runtime: "pi"}, choiceErr: errors.New("locked")},
			want:     outbound.AgentChoice{},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			agent := &fakeAgent{answers: map[string]string{"/wt/a": "REQUEST: x\nSOLUTION: y"}}
			generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, test.settings, &fakeReplies{}, agent, &fakeStore{})

			_, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

			require.NoError(t, err)
			require.NotEmpty(t, agent.choices)
			for _, got := range agent.choices {
				assert.Equal(t, test.want, got)
			}
		})
	}
}
