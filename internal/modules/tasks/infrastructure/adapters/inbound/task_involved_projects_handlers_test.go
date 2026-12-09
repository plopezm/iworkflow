package inbound

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

type storedProjectsFake struct{ projects []models.TaskProject }

func (f storedProjectsFake) Execute(context.Context, models.TaskID) ([]models.TaskProject, error) {
	return f.projects, nil
}

func involvedDetail(t *testing.T, extras []models.TaskProject) (*DetailHandlers, models.Task) {
	t.Helper()
	task := newDiffTaskForTest(t)
	task.Status = models.StatusRunning
	task.BaseBranch = "origin/develop"
	own := models.WorkspaceRef{ID: task.WorkspaceID, Name: "own", Path: "/repos/own"}
	web := models.WorkspaceRef{ID: "ws-web", Name: "web", Path: "/repos/web", BaseBranch: "main"}
	return NewDetailHandlers(DetailUseCases{
		Get:                &tabsTaskFake{task: task},
		Events:             detailHistoryFake{},
		ListAttachments:    detailAttachmentsFake{},
		Workspaces:         workspacesFake{all: []models.WorkspaceRef{own, web}},
		ListProjects:       storedProjectsFake{projects: extras},
		SetRelatedProjects: &setRelatedFake{},
	}, time.Now), task
}

func TestActionsTabListsTheInvolvedProjectsOfAMultiProjectTask(t *testing.T) {
	t.Parallel()
	h, task := involvedDetail(t, []models.TaskProject{{WorkspaceID: "ws-web"}})

	body := postRelated(t, h, task, url.Values{}).Body.String()

	assert.Contains(t, body, "data-involved-projects")
	assert.Contains(t, body, "own")
	assert.Contains(t, body, "origin/develop", "the primary project shows the base branch of the task")
	assert.Contains(t, body, "web")
	assert.Contains(t, body, "main", "an extra project without base branch shows the one of its workspace")
}

func TestActionsTabShowsNoInvolvedProjectsForASingleProjectTask(t *testing.T) {
	t.Parallel()
	h, task := involvedDetail(t, nil)

	body := postRelated(t, h, task, url.Values{}).Body.String()

	assert.NotContains(t, body, "data-involved-projects")
}
