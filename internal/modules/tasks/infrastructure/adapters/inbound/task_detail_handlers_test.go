package inbound

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// btwThreadsFake is the btw thread of a task as the detail page reads it.
type btwThreadsFake struct {
	thread models.BtwThread
	ok     bool
}

func (f btwThreadsFake) Snapshot(models.TaskID) (models.BtwThread, bool) {
	return f.thread, f.ok
}

// capabilitiesFake answers the btw capability and remembers which runtime the page asked about.
type capabilitiesFake struct {
	btw   bool
	asked []*models.RuntimeID
	// launched is what BtwAvailable answers: the btw adapter of the launch a task that names no runtime recorded.
	launched bool
}

func (f *capabilitiesFake) RuntimeCapabilities(runtime *models.RuntimeID) models.AgentCapabilities {
	f.asked = append(f.asked, runtime)
	return models.AgentCapabilities{Btw: f.btw}
}

func (f *capabilitiesFake) BtwAvailable(models.TaskID) bool {
	return f.launched
}

// btwDetailTask is a running task whose agent is claude, the runtime that answers btw questions.
func btwDetailTask(t *testing.T) models.Task {
	t.Helper()
	claude, err := models.ParseRuntimeID("claude")
	require.NoError(t, err)
	task := newRunningTaskForTabs(t)
	task.Agent.Runtime = &claude
	return task
}

func btwDetailHandlers(task models.Task, caps RuntimeCapabilityReader, threads BtwThreadReader) *DetailHandlers {
	return NewDetailHandlers(DetailUseCases{
		Get:             &tabsTaskFake{task: task},
		Events:          tabsHistoryFake{},
		ListAttachments: tabsAttachmentsFake{},
		Capabilities:    caps,
		BtwThreads:      threads,
	}, time.Now)
}

// The chat never shows a btw thread: the answers live in their tabs, so a reload restores none of them into the page.
func TestDetailPageShowsNoBtwThreadInTheChatEvenWhenItHasOne(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	caps := &capabilitiesFake{btw: true}
	thread := models.BtwThread{
		ForkedAt: time.Date(2026, 12, 19, 14, 32, 0, 0, time.UTC),
		Turns:    []models.BtwTurn{{Question: "Restored question", Answer: "Restored answer", Status: models.BtwTurnDone}},
	}
	h := btwDetailHandlers(task, caps, btwThreadsFake{thread: thread, ok: true})

	recorder := serveDetailPageForTest(t, h, task.ID.String())

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "data-btw-form", "the composer offers the btw mode")
	assert.NotContains(t, body, "btw-thread-")
	assert.NotContains(t, body, "Restored question")
	assert.NotContains(t, body, "Restored answer")
	require.NotEmpty(t, caps.asked)
	assert.Equal(t, task.Agent.Runtime, caps.asked[0], "the capability is read for the runtime of the task")
}

func TestDetailPageOffersBtwOnlyWhenTheRuntimeAnswersIt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		caps     RuntimeCapabilityReader
		wantForm bool
	}{
		"runtime with btw":     {caps: &capabilitiesFake{btw: true}, wantForm: true},
		"runtime without btw":  {caps: &capabilitiesFake{btw: false}, wantForm: false},
		"no capability reader": {caps: nil, wantForm: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task := btwDetailTask(t)
			thread := models.BtwThread{Turns: []models.BtwTurn{{Question: "Hidden question", Answer: "Hidden answer", Status: models.BtwTurnDone}}}
			h := btwDetailHandlers(task, tc.caps, btwThreadsFake{thread: thread, ok: true})

			recorder := serveDetailPageForTest(t, h, task.ID.String())

			require.Equal(t, http.StatusOK, recorder.Code)
			body := recorder.Body.String()
			if tc.wantForm {
				assert.Contains(t, body, "data-btw-form", "a runtime with btw offers the btw mode of the composer")
			} else {
				assert.NotContains(t, body, "data-btw-form", "a runtime without btw offers no btw mode")
			}
			assert.NotContains(t, body, "btw-thread-", "the chat shows no btw thread")
			assert.NotContains(t, body, "Hidden question", "the chat shows no btw question")
		})
	}
}

func TestDetailPageShowsNoBtwPlaceholderInTheChatWhenNoThreadExists(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	h := btwDetailHandlers(task, &capabilitiesFake{btw: true}, btwThreadsFake{ok: false})

	recorder := serveDetailPageForTest(t, h, task.ID.String())

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "data-btw-form")
	assert.NotContains(t, body, "btw-thread-")
}
