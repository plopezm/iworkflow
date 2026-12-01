package state_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The project of the view is part of the layout, so every address built from the layout keeps it.
func TestDiffLayoutProjectIsReadFromTheQueryAndKeptInTheAddresses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		query       url.Values
		wantProject string
		wantInPath  bool
	}{
		{name: "no project", query: url.Values{}, wantProject: "", wantInPath: false},
		{name: "project of an extra repository", query: url.Values{"project": {"ws-api"}}, wantProject: "ws-api", wantInPath: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			layout := state.ParseDiffLayout(tt.query)
			view := state.NewDiffView("sc1", "task-1", dto.TaskDiffDTO{}, layout)

			assert.Equal(t, tt.wantProject, layout.Project)
			assert.Equal(t, tt.wantInPath, containsProject(state.DiffViewPath(view, layout)))
			assert.Equal(t, tt.wantInPath, containsProject(state.DiffReportPath("task-1", "sc1", "plain", layout)))
			assert.Equal(t, tt.wantInPath, containsProject(state.DiffReportPollPath("task-1", "sc1", layout)))
		})
	}
}

// Switching the mode of the view keeps the project of the view.
func TestDiffLayoutWithModeKeepsTheProject(t *testing.T) {
	t.Parallel()
	layout := state.DefaultDiffLayout().WithProject("ws-api").WithMode(state.ViewSplit)

	assert.Equal(t, "ws-api", layout.Project)
	assert.Equal(t, state.ViewSplit, layout.Mode)
}

// The editor of a file of a container task is addressed with the folder of its repository in front, so the save
// reaches the repository the file lives in.
func TestDiffViewEditPathCarriesTheRepoFolderOfAContainerTask(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		folder string
		want   string
	}{
		{name: "single-project task keeps the path of the diff", folder: "", want: "src/a.rs"},
		{name: "container task prefixes the repository folder", folder: "api", want: "api/src/a.rs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			view := state.NewDiffView("sc1", "task-1", dto.TaskDiffDTO{}, state.DefaultDiffLayout())
			view.Folder = tt.folder

			assert.Equal(t, tt.want, view.EditPath(state.FileDiff{Path: "src/a.rs"}))
		})
	}
}

// containsProject says whether an address names a project.
func containsProject(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return true
	}
	return parsed.Query().Has("project")
}
