package inbound

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task that names no runtime offers btw (the composer, the thread and the entry) exactly when its recorded launch has a
// btw adapter. A task never launched, or launched in a terminal, offers none, whatever the runtime defaults say.
func TestTaskThatNamesNoRuntimeOffersBtwOnlyWhenItsLaunchAnswersIt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		launched bool
		offered  bool
	}{
		"launch with btw":            {launched: true, offered: true},
		"never launched or terminal": {launched: false, offered: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task := newRunningTaskForTabs(t)
			require.Nil(t, task.Agent.Runtime, "the task names no runtime")
			live := models.StoredBtwQuestion{ID: "q-launch", ConversationID: "q-launch", Question: "Launch question", Answer: "Launch answer", Status: models.BtwTurnDone}
			caps := &capabilitiesFake{launched: tc.launched}
			h := NewDetailHandlers(DetailUseCases{
				Get:             &tabsTaskFake{task: task},
				Events:          tabsHistoryFake{},
				ListAttachments: tabsAttachmentsFake{},
				Capabilities:    caps,
				BtwLive:         btwLiveFake{turn: live, ok: true},
				BtwQuestions:    btwQuestionsFake{},
			}, time.Now)

			page := serveDetailPageForTest(t, h, task.ID.String())
			require.Equal(t, http.StatusOK, page.Code)

			body := page.Body.String()
			// The entry of the Actions panel links to the questions of the task; the panel shows it only when btw is offered.
			questionsLink := `href="/tasks/` + task.ID.String() + `/questions"`
			if tc.offered {
				assert.Contains(t, body, `data-btw-form`, "the composer offers btw")
				assert.Contains(t, body, questionsLink, "the btw entry is offered")
				assert.NotContains(t, body, "btw-thread-", "the chat shows no btw thread")
				assert.NotContains(t, body, "Launch question", "the answer is read in its tab, not in the chat")
				return
			}
			assert.NotContains(t, body, `data-btw-form`, "the composer offers no btw")
			assert.NotContains(t, body, "btw-thread-", "no thread is shown")
			assert.NotContains(t, body, "Launch question")
			assert.NotContains(t, body, questionsLink, "the btw entry is not offered")
		})
	}
}
