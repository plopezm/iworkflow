package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

var captureNow = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

const summaryBlock = "<task_summary>\n- Adds the login form\n- Wires the session\n</task_summary>"

func captureSource() *fakeSource {
	return &fakeSource{tasks: []outbound.TaskInfo{
		{ID: "a", Title: "Add login", Prompt: "Make a login", Status: "merged", Dir: "/wt/a"},
		{ID: "b", Title: "Without folder", Prompt: "No folder", Status: "merged"},
	}}
}

// The newest agent message with a summary block is saved, stamped with the capture time.
func TestCaptureKeyPointsSavesTheSummaryBlockOfTheLastMessage(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{}
	replies := &fakeReplies{texts: map[string][]string{"a": {"thinking aloud", "Done.\n" + summaryBlock}}}
	capture := application.NewCaptureKeyPoints(captureSource(), replies, &fakeSettings{enabled: true}, store, func() time.Time { return captureNow })

	require.NoError(t, capture.Execute(context.Background(), "a"))

	assert.Equal(t, "- Adds the login form\n- Wires the session", store.points["a"])
	assert.Equal(t, captureNow, store.savedAt)
}

// A newer message without a block does not hide an older one that has it: the scan goes back until one does.
func TestCaptureKeyPointsGoesBackToTheNewestMessageWithABlock(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{}
	replies := &fakeReplies{texts: map[string][]string{"a": {
		"<task_summary>\n- older\n</task_summary>",
		"<task_summary>\n- newest with a block\n</task_summary>",
		"a last message without a block",
	}}}
	capture := application.NewCaptureKeyPoints(captureSource(), replies, &fakeSettings{enabled: true}, store, func() time.Time { return captureNow })

	require.NoError(t, capture.Execute(context.Background(), "a"))

	assert.Equal(t, "- newest with a block", store.points["a"])
}

// A capture that finds no block leaves nothing behind: the summary falls back to the request of the task.
func TestCaptureKeyPointsWithoutAnyBlockSavesNothing(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{points: map[string]string{"a": "- stale points of an earlier finish"}}
	replies := &fakeReplies{texts: map[string][]string{"a": {"no summary here"}}}
	capture := application.NewCaptureKeyPoints(captureSource(), replies, &fakeSettings{enabled: true}, store, func() time.Time { return captureNow })

	err := capture.Execute(context.Background(), "a")

	require.ErrorIs(t, err, application.ErrNoKeyPoints)
	assert.NotContains(t, store.points, "a", "the previous points are cleared, none are saved")
	assert.Zero(t, store.saves)
}

// A task without any agent message has no key points, and that is not an error of the store.
func TestCaptureKeyPointsWithoutMessagesIsNoKeyPoints(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{}
	capture := application.NewCaptureKeyPoints(captureSource(), &fakeReplies{}, &fakeSettings{enabled: true}, store, func() time.Time { return captureNow })

	require.ErrorIs(t, capture.Execute(context.Background(), "a"), application.ErrNoKeyPoints)
	assert.Zero(t, store.saves)
}

// With the switch off no message is read and nothing is saved, but the previous points are still cleared.
func TestCaptureKeyPointsWhileTheSwitchIsOffSavesNothing(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{points: map[string]string{"a": "- points of an earlier finish"}}
	replies := &fakeReplies{texts: map[string][]string{"a": {summaryBlock}}, err: errors.New("must not be read")}
	capture := application.NewCaptureKeyPoints(captureSource(), replies, &fakeSettings{enabled: false}, store, func() time.Time { return captureNow })

	require.NoError(t, capture.Execute(context.Background(), "a"))

	assert.NotContains(t, store.points, "a")
	assert.Zero(t, store.saves)
}

// A task that does not exist is rejected before anything is cleared.
func TestCaptureKeyPointsUnknownTaskChangesNothing(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{points: map[string]string{"zzz": "- kept"}}
	capture := application.NewCaptureKeyPoints(captureSource(), &fakeReplies{}, &fakeSettings{enabled: true}, store, func() time.Time { return captureNow })

	err := capture.Execute(context.Background(), "zzz")

	require.ErrorIs(t, err, application.ErrTaskNotFound)
	assert.Equal(t, 0, store.deletes)
	assert.Equal(t, "- kept", store.points["zzz"])
}

func TestCaptureKeyPointsReportsEveryFailure(t *testing.T) {
	t.Parallel()
	storeFails := errors.New("disk full")
	readFails := errors.New("database is locked")
	tests := map[string]struct {
		settings *fakeSettings
		replies  *fakeReplies
		store    *fakeKeyPoints
		wantErr  error
	}{
		"the switch cannot be read": {
			settings: &fakeSettings{err: readFails}, replies: &fakeReplies{}, store: &fakeKeyPoints{}, wantErr: readFails,
		},
		"the messages cannot be read": {
			settings: &fakeSettings{enabled: true}, replies: &fakeReplies{err: readFails}, store: &fakeKeyPoints{}, wantErr: readFails,
		},
		"the points cannot be saved": {
			settings: &fakeSettings{enabled: true},
			replies:  &fakeReplies{texts: map[string][]string{"a": {summaryBlock}}},
			store:    &fakeKeyPoints{saveErr: storeFails},
			wantErr:  storeFails,
		},
		"the previous points cannot be cleared": {
			settings: &fakeSettings{enabled: true}, replies: &fakeReplies{}, store: &fakeKeyPoints{deleteErr: storeFails}, wantErr: storeFails,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			capture := application.NewCaptureKeyPoints(captureSource(), tc.replies, tc.settings, tc.store, func() time.Time { return captureNow })

			err := capture.Execute(context.Background(), "a")

			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

// Capturing again replaces the points of the previous finish.
func TestCaptureKeyPointsCapturesAgainAfterAFinishAgain(t *testing.T) {
	t.Parallel()
	store := &fakeKeyPoints{}
	replies := &fakeReplies{texts: map[string][]string{"a": {"<task_summary>\n- first finish\n</task_summary>"}}}
	settings := &fakeSettings{enabled: true}
	require.NoError(t, application.NewCaptureKeyPoints(captureSource(), replies, settings, store, func() time.Time { return captureNow }).Execute(context.Background(), "a"))

	replies.texts["a"] = append(replies.texts["a"], "<task_summary>\n- second finish\n</task_summary>")
	require.NoError(t, application.NewCaptureKeyPoints(captureSource(), replies, settings, store, func() time.Time { return captureNow }).Execute(context.Background(), "a"))

	assert.Equal(t, "- second finish", store.points["a"])
}
