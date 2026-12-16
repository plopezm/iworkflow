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

// The explanation of a task is its stored key points when there are some, and its request otherwise. The agent is
// never involved: the summary costs no tokens.
func TestGenerateSummaryExplanationSource(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		points   *fakeKeyPoints
		want     []string
		wantNone []string
	}{
		"stored points replace the request of task a": {
			points:   &fakeKeyPoints{points: map[string]string{"a": "- Adds the login form\n- Wires the session"}},
			want:     []string{"- Adds the login form\n- Wires the session", "Move code"},
			wantNone: []string{"Make a login"},
		},
		"no stored points uses the requests": {
			points: &fakeKeyPoints{},
			want:   []string{"Make a login", "Move code"},
		},
		"blank stored points use the request": {
			points: &fakeKeyPoints{points: map[string]string{"a": "   "}},
			want:   []string{"Make a login"},
		},
		"a failing store falls back to the requests": {
			points: &fakeKeyPoints{getErr: errors.New("database locked")},
			want:   []string{"Make a login", "Move code"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, store, tc.points)

			result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

			require.NoError(t, err)
			saved := string(store.files[result.Name])
			for _, text := range tc.want {
				assert.Contains(t, saved, text)
			}
			for _, text := range tc.wantNone {
				assert.NotContains(t, saved, text)
			}
		})
	}
}

// Stored points replace the explanation only; the link of the task is still resolved.
func TestGenerateSummaryStoredPointsKeepTheLink(t *testing.T) {
	t.Parallel()
	links := &fakeLinks{links: map[string]outbound.Link{"a": {Label: "PROJ-1", URL: "https://jira.example/PROJ-1"}}}
	points := &fakeKeyPoints{points: map[string]string{"a": "- Adds the login form"}}
	store := &fakeStore{}
	generate := application.NewGenerateSummary(sampleSource(), links, &fakeSettings{enabled: true}, store, points)

	result, err := generate.Execute(context.Background(), newRange(t, "2026-12-01", "2026-12-07"))

	require.NoError(t, err)
	saved := string(store.files[result.Name])
	assert.Contains(t, saved, "[PROJ-1](https://jira.example/PROJ-1)")
	assert.Contains(t, saved, "- Adds the login form")
}
