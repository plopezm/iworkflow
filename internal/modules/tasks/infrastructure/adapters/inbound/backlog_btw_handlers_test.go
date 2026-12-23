package inbound

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task reset to backlog has no session, and its reset deleted its btw questions: its page offers no btw entry, even on
// a runtime that answers btw.
func TestBacklogPageOffersNoBtwEntryAfterAReset(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	task.Status = models.StatusBacklog
	h := NewDetailHandlers(DetailUseCases{
		Get:             &tabsTaskFake{task: task},
		Events:          tabsHistoryFake{},
		ListAttachments: tabsAttachmentsFake{},
		Capabilities:    &capabilitiesFake{btw: true},
		BtwQuestions:    btwQuestionsFake{},
	}, time.Now)

	recorder := serveDetailPageForTest(t, h, task.ID.String())

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "/questions", "a backlog task offers no btw entry")
}
