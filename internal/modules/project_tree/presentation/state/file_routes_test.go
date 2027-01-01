package state

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// A file opened from another screen posts to the routes it was given, so its saves and polls stay under that screen.
func TestFileViewPostsToTheRoutesItWasGiven(t *testing.T) {
	t.Parallel()
	workspace := models.WorkspaceScope(uuid.New())
	base := "/tasks/t1/related/" + workspace.Wire() + "/file"
	view := FileView{Scope: workspace, Path: "a.go", Routes: FileRoutes{Body: base, Save: base, State: base + "/state"}}

	assert.Equal(t, base, view.SaveURL())
	assert.Equal(t, base+"/state", view.StateURL())
	assert.Equal(t, base+"?path=a.go&scope="+workspace.Wire(), view.ReloadURL())
}

// A file of the project tree keeps the project tree's endpoints.
func TestFileViewWithoutRoutesKeepsTheProjectTreeEndpoints(t *testing.T) {
	t.Parallel()
	workspace := models.WorkspaceScope(uuid.New())
	view := FileView{Scope: workspace, Path: "a.go"}

	assert.Equal(t, PathFile, view.SaveURL())
	assert.Equal(t, PathFileState, view.StateURL())
	assert.Equal(t, FileBodyURL(workspace.Wire(), "a.go"), view.ReloadURL())
}
