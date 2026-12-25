package inbound

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// followUpFake accepts or refuses follow-ups, and remembers which conversation and question each one carried.
type followUpFake struct {
	err           error
	conversations []string
	asked         []string
}

func (f *followUpFake) Ask(context.Context, models.TaskID, string) (models.StoredBtwQuestion, error) {
	return models.StoredBtwQuestion{}, f.err
}

func (f *followUpFake) FollowUp(_ context.Context, _ models.TaskID, conversationID string, raw string) (models.StoredBtwQuestion, error) {
	f.conversations = append(f.conversations, conversationID)
	f.asked = append(f.asked, raw)
	return models.StoredBtwQuestion{}, f.err
}

// A follow-up posted from a window goes to the conversation of the window. An accepted one clears the notice, announces the
// new turn, and answers with no error; a refused one answers its reason in the notice of the box, with the refusal status.
func TestBtwFollowUpPostGoesToItsConversationAndShowsRefusals(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantText   string
		wantEvent  bool
	}{
		{name: "accepted", wantStatus: http.StatusOK, wantEvent: true},
		{name: "busy", err: werrors.ErrBtwBusy, wantStatus: http.StatusConflict, wantText: "A btw answer is still being written."},
		{name: "unknown conversation", err: werrors.ErrBtwQuestionNotFound, wantStatus: http.StatusNotFound, wantText: "The btw conversation does not exist."},
		{name: "not runnable", err: werrors.ErrBtwNotRunnable, wantStatus: http.StatusConflict, wantText: "The task has no session to ask about."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ask := &followUpFake{err: tc.err}
			h := NewDetailHandlers(DetailUseCases{BtwAsk: ask}, time.Now)

			rec := postAskBox(t, h, i18n.En, "/tasks/"+id+"/questions/q-root/ask?scope=s1", url.Values{"message": {"¿Y los tests?"}})

			require.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, []string{"q-root"}, ask.conversations, "the follow-up goes to the conversation of its window")
			assert.Equal(t, []string{"¿Y los tests?"}, ask.asked)
			body := rec.Body.String()
			assert.Contains(t, body, `id="btw-notice-s1"`, "the answer is the notice of the box, so the typed text stays in the box")
			if tc.wantText != "" {
				assert.Contains(t, body, tc.wantText)
			} else {
				assert.NotContains(t, body, "text-error", "an accepted follow-up shows no error")
			}
			if tc.wantEvent {
				assert.Equal(t, "btw-questions-changed", rec.Header().Get("HX-Trigger"))
			} else {
				assert.Empty(t, rec.Header().Get("HX-Trigger"))
			}
		})
	}
}
