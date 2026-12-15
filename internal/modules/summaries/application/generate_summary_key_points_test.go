package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// The explanation of a task comes from its stored key points when there are some, and from the agent otherwise.
func TestGenerateSummaryExplanationSource(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		points     *fakeKeyPoints
		wantDirs   []string // the folders the agent ran in
		wantInTask string
	}{
		"stored points are used without asking the agent for task a": {
			points:     &fakeKeyPoints{points: map[string]string{"a": "- Adds the login form\n- Wires the session"}},
			wantDirs:   []string{"/wt/b"},
			wantInTask: "- Adds the login form\n- Wires the session",
		},
		"no stored points asks the agent": {
			points:     &fakeKeyPoints{},
			wantDirs:   []string{"/wt/a", "/wt/b"},
			wantInTask: "Agent says.",
		},
		"blank stored points ask the agent": {
			points:     &fakeKeyPoints{points: map[string]string{"a": "   "}},
			wantDirs:   []string{"/wt/a", "/wt/b"},
			wantInTask: "Agent says.",
		},
		"a failing store falls back to the agent": {
			points:     &fakeKeyPoints{getErr: errors.New("database locked")},
			wantDirs:   []string{"/wt/a", "/wt/b"},
			wantInTask: "Agent says.",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			explainer := &fakeExplainer{answer: "Agent says."}
			store := &fakeStore{}
			generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, explainer, store, tc.points)

			result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

			require.NoError(t, err)
			saved := string(store.files[result.Name])
			assert.Equal(t, tc.wantDirs, explainer.dirs)
			assert.Contains(t, saved, tc.wantInTask)
		})
	}
}

// Stored points replace the explanation only; the link of the task is still resolved.
func TestGenerateSummaryStoredPointsKeepTheLink(t *testing.T) {
	t.Parallel()
	links := &fakeLinks{links: map[string]outbound.Link{"a": {Label: "PROJ-1", URL: "https://jira.example/PROJ-1"}}}
	points := &fakeKeyPoints{points: map[string]string{"a": "- Adds the login form"}}
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), links, &fakeExplainer{answer: "Agent says."}, store, points)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "[PROJ-1](https://jira.example/PROJ-1)")
	assert.Contains(t, saved, "- Adds the login form")
}
