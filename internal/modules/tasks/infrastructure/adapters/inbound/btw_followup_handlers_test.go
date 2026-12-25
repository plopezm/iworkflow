package inbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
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

// A conversation of several turns reads oldest first, is named and dated by its first question, and the live text goes to
// the turn being written only.
func TestBtwWindowOfSeveralTurnsShowsThemInOrderWithTheLiveTextInItsTurn(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	first := storedBtwQuestion("q-root", "¿Primera?", models.BtwTurnDone, "respuesta uno")
	second := storedBtwQuestion("q-next", "¿Segunda?", models.BtwTurnStreaming, "")
	second.ConversationID = first.ID
	second.AskedAt = first.AskedAt.Add(48 * time.Hour)
	live := second
	live.Answer = "parcial dos"
	h := NewDetailHandlers(DetailUseCases{
		BtwQuestions: btwQuestionsFake{questions: []models.StoredBtwQuestion{second, first}}, // newest first, as stored
		BtwLive:      btwLiveFake{ok: true, turn: live},
	}, time.Now)
	ctx := inLanguage(i18n.En)
	route := btwQuestionRoute(t, h)
	params := dock.Params{"id": id, "question": first.ID}

	assert.Equal(t, "¿Primera?", route.Title(ctx, params))
	var out strings.Builder
	require.NoError(t, route.Render(ctx, params).Render(ctx, &out))
	body := out.String()
	last := -1
	for _, text := range []string{"¿Primera?", "respuesta uno", "¿Segunda?", "parcial dos"} {
		at := strings.LastIndex(body, text)
		require.Greater(t, at, last, "%q is out of order", text)
		last = at
	}
	assert.Equal(t, 1, strings.Count(body, "parcial dos"), "the live text belongs to one turn")
	list := serveDetailRoute(t, h, i18n.En, "/tasks/"+id+"/questions-body").Body.String()
	assert.Contains(t, list, first.AskedAt.Local().Format(btwTimeLayout), "the card is dated by the first question")
	assert.NotContains(t, list, second.AskedAt.Local().Format(btwTimeLayout))
}

// A follow-up that never reaches the use case answers its reason in the notice of the box.
func TestBtwFollowUpPostRefusesWhatItCannotAsk(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	tests := []struct {
		name       string
		task       string
		body       string
		noAsker    bool
		wantStatus int
		wantText   string
	}{
		{name: "invalid task", task: "not-a-uuid", body: "message=x", wantStatus: http.StatusBadRequest, wantText: "The task identifier is not valid."},
		{name: "unreadable form", task: id, body: "message=%zz", wantStatus: http.StatusBadRequest, wantText: "The question could not be read."},
		{name: "no asker", task: id, body: "message=x", noAsker: true, wantStatus: http.StatusConflict, wantText: "This agent does not support btw."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ask := &followUpFake{}
			useCases := DetailUseCases{BtwAsk: ask}
			if tc.noAsker {
				useCases = DetailUseCases{}
			}
			router := chi.NewRouter()
			NewDetailHandlers(useCases, time.Now).Mount(router)
			req := httptest.NewRequest(http.MethodPost, "/tasks/"+tc.task+"/questions/q-root/ask?scope=s1", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req.WithContext(inLanguage(i18n.En)))

			require.Equal(t, tc.wantStatus, rec.Code)
			assert.Contains(t, rec.Body.String(), `id="btw-notice-s1"`)
			assert.Contains(t, rec.Body.String(), tc.wantText)
			assert.Empty(t, ask.asked, "nothing is asked")
			assert.Empty(t, rec.Header().Get("HX-Trigger"))
		})
	}
}
