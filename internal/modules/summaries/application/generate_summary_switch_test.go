package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
)

// The summary block switch decides which text describes a task: the stored notes only while it is on and readable;
// the original request otherwise. The generated document never comes from an agent either way.
func TestGenerateSummaryUsesTheNotesOnlyWhileTheSwitchIsOn(t *testing.T) {
	t.Parallel()
	const notes = "- Adds the login form"
	storedNotes := func() *fakeKeyPoints {
		return &fakeKeyPoints{points: map[string]string{"a": notes}}
	}
	tests := map[string]struct {
		settings  *fakeSettings
		points    *fakeKeyPoints
		wantText  string
		notInText string
	}{
		"off with stored notes is built from the request only": {
			settings: &fakeSettings{enabled: false}, points: storedNotes(),
			wantText: "Make a login", notInText: "Adds the login form",
		},
		"on with stored notes uses the notes": {
			settings: &fakeSettings{enabled: true}, points: storedNotes(),
			wantText: "Adds the login form", notInText: "Make a login",
		},
		"on without notes uses the request": {
			settings: &fakeSettings{enabled: true}, points: &fakeKeyPoints{},
			wantText: "Make a login", notInText: "Adds the login form",
		},
		"off without notes uses the request": {
			settings: &fakeSettings{enabled: false}, points: &fakeKeyPoints{},
			wantText: "Make a login", notInText: "Adds the login form",
		},
		"a switch that cannot be read is built from the request only": {
			settings: &fakeSettings{enabled: true, err: errors.New("database is locked")}, points: storedNotes(),
			wantText: "Make a login", notInText: "Adds the login form",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			rng := newRange(t, "2026-12-01", "2026-12-07")
			generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, tc.settings, store, tc.points)

			generated, err := generate.Execute(context.Background(), rng)

			require.NoError(t, err)
			doc := string(store.files[generated.Name])
			assert.Equal(t, application.FileName(rng), generated.Name)
			assert.Contains(t, doc, tc.wantText)
			assert.NotContains(t, doc, tc.notInText)
		})
	}
}
