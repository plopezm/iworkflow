package inbound

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// controlGetPattern reads the address of every htmx control of a fragment: the buttons of the toolbar and the region
// itself. The project tabs are links to their own repositories, so they are not among them.
var controlGetPattern = regexp.MustCompile(`<(?:button|div)[^>]*hx-get="([^"]*)"`)

// multiProjectDiffTask is a task of ws-1 whose container holds two repositories: demo (the primary) and api.
func multiProjectDiffTask(t *testing.T) (models.Task, []application.TaskRepo) {
	t.Helper()
	task := newDiffTaskForTest(t)
	task.WorkspaceID = "ws-1"
	container := task.WorktreePath
	return task, []application.TaskRepo{
		{WorkspaceID: "ws-1", RepoPath: "/repos/demo", WorktreePath: container + "/demo", BaseBranch: "main"},
		{WorkspaceID: "ws-api", RepoPath: "/repos/api", WorktreePath: container + "/api", BaseBranch: "develop"},
	}
}

// The view reads the diff of the project named by the query; without one, the primary repository.
func TestDiffViewReadsTheProjectOfTheQuery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{name: "no project reads the primary repository", query: "", want: ""},
		{name: "project reads that repository", query: "project=ws-api", want: "ws-api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			task, repos := multiProjectDiffTask(t)
			reader := &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}, repos: repos}
			h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

			code, _ := diffViewRequest(t, h, i18n.En, task.ID.String(), tt.query)

			assert.Equal(t, http.StatusOK, code)
			assert.Equal(t, []string{tt.want}, reader.projects)
		})
	}
}

// A multi-project task shows one tab per repository, labelled with the folder of the repository.
func TestDiffViewShowsOneTabPerRepoOfAMultiProjectTask(t *testing.T) {
	t.Parallel()
	task, repos := multiProjectDiffTask(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}, repos: repos})

	_, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "")

	assert.Contains(t, body, `class="diff-segmented diff-projects"`)
	assert.Contains(t, body, ">demo</a>")
	assert.Contains(t, body, ">api</a>")
	assert.Contains(t, body, "project=ws-1")
	assert.Contains(t, body, "project=ws-api")
}

// A single-project task renders as it did before: no tabs and no project in any address of the view.
func TestDiffTabOfASingleProjectTaskIsUnchanged(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	reader := singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch})
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

	body := renderDiffTab(t, h, i18n.En, task.ID.String())

	assert.NotContains(t, body, "diff-projects")
	assert.NotContains(t, body, "project=")
	assert.Equal(t, []string{""}, reader.projects)
}

// The controls of the diff view keep the project of the view, so each one answers the same repository.
func TestDiffViewControlsKeepTheProjectOfTheView(t *testing.T) {
	t.Parallel()
	task, repos := multiProjectDiffTask(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}, repos: repos})

	_, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "project=ws-api&view=split")

	// The file editors address their file by its path, which carries the folder of the repository instead.
	controls := 0
	for _, match := range controlGetPattern.FindAllStringSubmatch(body, -1) {
		if !strings.Contains(match[1], "/diff/") {
			continue
		}
		controls++
		assert.Contains(t, match[1], "project=ws-api", match[1])
	}
	assert.GreaterOrEqual(t, controls, 6)
}

// The explanation of the report reads the worktree of the repository of the project, not the task folder.
func TestDiffReportExplainedRunsInTheRepoOfTheProject(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		query   string
		project string
		wantDir string
	}{
		{name: "no project explains the primary repository", query: "action=explained", project: "", wantDir: "/demo"},
		{name: "project explains its repository", query: "action=explained&project=ws-api", project: "ws-api", wantDir: "/api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			task, repos := multiProjectDiffTask(t)
			reader := &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}, repos: repos}
			explain := &explainFake{}
			h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: reader, Explain: explain})

			code, _ := diffReportRequest(t, h, i18n.En, task.ID.String(), tt.query)

			assert.Equal(t, http.StatusOK, code)
			require.Len(t, explain.starts, 1)
			assert.True(t, strings.HasSuffix(explain.starts[0].Dir, tt.wantDir), explain.starts[0].Dir)
			assert.Equal(t, []string{tt.project}, reader.projects)
		})
	}
}

// A project that the repository list of the task does not name is a failed diff in the view and in the explained report alike:
// the repository of the project cannot be resolved, so neither shows the diff of an unknown folder, and no explanation starts.
func TestDiffOfAProjectMissingFromTheRepoListFailsInEveryReport(t *testing.T) {
	t.Parallel()
	task, repos := multiProjectDiffTask(t)
	repos = repos[:1]
	diff := models.TaskDiff{Patch: diffTestPatch}
	view := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: diff, repos: repos})
	explained := &explainFake{}
	report := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: &diffReaderFake{diff: diff, repos: repos}, Explain: explained})

	_, viewBody := diffViewRequest(t, view, i18n.En, task.ID.String(), "project=ws-api")
	_, reportBody := diffReportRequest(t, report, i18n.En, task.ID.String(), "action=explained&project=ws-api")

	assert.Contains(t, viewBody, msgDiffUnavailable.En)
	assert.Contains(t, reportBody, msgDiffUnavailable.En)
	assert.Empty(t, explained.starts)
}

// A project the task does not have is a failed diff: the view says so without the internal text.
func TestDiffViewOfAnUnknownProjectShowsTheFailure(t *testing.T) {
	t.Parallel()
	task, repos := multiProjectDiffTask(t)
	reader := &diffReaderFake{err: werrors.InvalidTaskProject("ws-web"), repos: repos}
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

	code, body := diffViewRequest(t, h, i18n.Es, task.ID.String(), "project=ws-web")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, msgDiffUnavailable.Es)
	assert.NotContains(t, body, "proyecto de la tarea inválido")
}
