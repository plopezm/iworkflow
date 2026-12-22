package inbound

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task reset to backlog keeps its stored questions and reaches them from its backlog body. It has no session, so it
// offers the entry only while it has questions, even on a runtime that answers btw.
func TestBacklogPageOffersTheBtwListOnlyWhenTheTaskHasQuestions(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		questions []models.StoredBtwQuestion
		want      bool
	}{
		"with stored questions": {
			questions: []models.StoredBtwQuestion{storedBtwQuestion("q-1", "¿Primera?", models.BtwTurnDone, "Respuesta")},
			want:      true,
		},
		"without questions": {want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task := btwDetailTask(t)
			task.Status = models.StatusBacklog
			h := NewDetailHandlers(DetailUseCases{
				Get:             &tabsTaskFake{task: task},
				Events:          tabsHistoryFake{},
				ListAttachments: tabsAttachmentsFake{},
				Capabilities:    &capabilitiesFake{btw: true},
				BtwQuestions:    btwQuestionsFake{questions: tc.questions},
			}, time.Now)

			recorder := serveDetailPageForTest(t, h, task.ID.String())

			require.Equal(t, http.StatusOK, recorder.Code)
			body := recorder.Body.String()
			if tc.want {
				assert.Contains(t, body, `data-dock-path="/tasks/`+task.ID.String()+`/questions"`)
			} else {
				assert.NotContains(t, body, "/questions", "a backlog task without questions offers no btw entry")
			}
		})
	}
}
