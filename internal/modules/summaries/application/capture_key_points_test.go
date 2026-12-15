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
)

// deadlineExplainer records whether the call it serves carries a deadline.
type deadlineExplainer struct {
	hasDeadline bool
	deadline    time.Time
	answer      string
}

func (f *deadlineExplainer) Explain(ctx context.Context, _ string, _ string) (string, error) {
	f.deadline, f.hasDeadline = ctx.Deadline()
	return f.answer, nil
}

var captureNow = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

func TestCaptureKeyPointsSavesOrRefusesTheAnswer(t *testing.T) {
	t.Parallel()
	agentDown := errors.New("agent down")
	diskFull := errors.New("disk full")
	tests := map[string]struct {
		taskID    string
		explainer *fakeExplainer
		store     *fakeKeyPoints
		wantErr   error // matched with ErrorIs; nil means success
		wantSaved string
		wantRuns  int // agent runs
	}{
		"the trimmed answer is saved": {
			taskID:    "a",
			explainer: &fakeExplainer{answer: "\n- Adds the login form\n- Wires the session\n"},
			store:     &fakeKeyPoints{},
			wantSaved: "- Adds the login form\n- Wires the session",
			wantRuns:  1,
		},
		"an empty answer saves nothing": {
			taskID:    "a",
			explainer: &fakeExplainer{answer: "   "},
			store:     &fakeKeyPoints{},
			wantErr:   application.ErrNoKeyPoints,
			wantRuns:  1,
		},
		"an agent failure saves nothing": {
			taskID:    "a",
			explainer: &fakeExplainer{err: agentDown},
			store:     &fakeKeyPoints{},
			wantErr:   agentDown,
			wantRuns:  1,
		},
		"a missing task saves nothing and runs no agent": {
			taskID:    "missing",
			explainer: &fakeExplainer{answer: "- point"},
			store:     &fakeKeyPoints{},
			wantErr:   application.ErrTaskNotFound,
		},
		"a task without a folder saves nothing and runs no agent": {
			taskID:    "d",
			explainer: &fakeExplainer{answer: "- point"},
			store:     &fakeKeyPoints{},
			wantErr:   application.ErrNoTaskFolder,
		},
		"a store failure is returned": {
			taskID:    "a",
			explainer: &fakeExplainer{answer: "- point"},
			store:     &fakeKeyPoints{saveErr: diskFull},
			wantErr:   diskFull,
			wantRuns:  1,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			capture := application.NewCaptureKeyPoints(sampleSource(), tc.explainer, tc.store, func() time.Time { return captureNow })

			err := capture.Execute(context.Background(), tc.taskID)

			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
			assert.Equal(t, tc.wantSaved, tc.store.points[tc.taskID])
			assert.Len(t, tc.explainer.prompts, tc.wantRuns)
		})
	}
}

func TestCaptureKeyPointsPromptAsksForBulletsInTheTaskFolder(t *testing.T) {
	t.Parallel()
	explainer := &fakeExplainer{answer: "- point"}
	store := &fakeKeyPoints{}
	capture := application.NewCaptureKeyPoints(sampleSource(), explainer, store, func() time.Time { return captureNow })

	require.NoError(t, capture.Execute(context.Background(), "a"))

	require.Len(t, explainer.prompts, 1)
	assert.Equal(t, []string{"/wt/a"}, explainer.dirs)
	prompt := explainer.prompts[0]
	assert.Contains(t, prompt, "3 to 6")
	assert.Contains(t, prompt, `"- "`)
	assert.Contains(t, prompt, "Do not modify any file")
	assert.Contains(t, prompt, "Make a login")
	assert.Contains(t, prompt, "feat: login form")
	assert.False(t, strings.Contains(prompt, "Summarize this development task"), "the prompt asks for key points, not the summary paragraphs")
}

func TestCaptureKeyPointsStampsWithTheClockAndRunsWithADeadline(t *testing.T) {
	t.Parallel()
	explainer := &deadlineExplainer{answer: "- point"}
	store := &fakeKeyPoints{}
	capture := application.NewCaptureKeyPoints(sampleSource(), explainer, store, func() time.Time { return captureNow })

	require.NoError(t, capture.Execute(context.Background(), "a"))

	assert.True(t, explainer.hasDeadline, "the agent run must be bounded")
	assert.WithinDuration(t, time.Now().Add(5*time.Minute), explainer.deadline, time.Minute)
	assert.Equal(t, captureNow, store.savedAt)
}
