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

func notesSource() *fakeSource {
	return &fakeSource{tasks: []outbound.TaskInfo{
		{ID: "a", Title: "Add login", Prompt: "Make a login", Status: "merged"},
	}}
}

func TestGetTaskNotesReturnsTheTaskAndItsSavedPoints(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		points     map[string]string
		getErr     error
		wantPoints string
		wantErr    error
	}{
		"saved points are returned trimmed": {
			points:     map[string]string{"a": "\n- Adds the login form\n- Wires the session\n"},
			wantPoints: "- Adds the login form\n- Wires the session",
		},
		"no saved points is not an error": {
			points: map[string]string{}, wantPoints: "",
		},
		"blank saved points count as none": {
			points: map[string]string{"a": "   \n "}, wantPoints: "",
		},
		"a failing store is an error": {
			points: map[string]string{}, getErr: errors.New("database is locked"), wantErr: errors.New("database is locked"),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeKeyPoints{points: tc.points, getErr: tc.getErr}

			notes, err := application.NewGetTaskNotes(notesSource(), store).Execute(context.Background(), "a")

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.getErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "Add login", notes.Task.Title)
			assert.Equal(t, "merged", notes.Task.Status)
			assert.Equal(t, tc.wantPoints, notes.Points)
		})
	}
}

func TestGetTaskNotesOfAnUnknownTaskIsNotFound(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{points: map[string]string{"zzz": "- stray"}}

	_, err := application.NewGetTaskNotes(notesSource(), store).Execute(context.Background(), "zzz")

	require.ErrorIs(t, err, application.ErrTaskNotFound)
}

func TestGetTaskNotesReportsASourceFailure(t *testing.T) {
	t.Parallel()
	loadFails := errors.New("workspace unreadable")
	source := &failingSource{err: loadFails}

	_, err := application.NewGetTaskNotes(source, &fakeKeyPoints{}).Execute(context.Background(), "a")

	require.ErrorIs(t, err, loadFails)
}

// failingSource fails every lookup.
type failingSource struct{ err error }

func (f *failingSource) List(context.Context) ([]outbound.TaskInfo, error) { return nil, f.err }

func (f *failingSource) Get(context.Context, string) (outbound.TaskInfo, bool, error) {
	return outbound.TaskInfo{}, false, f.err
}
