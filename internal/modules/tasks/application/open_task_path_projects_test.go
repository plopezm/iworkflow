package application_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// existingPaths is a PathExistence fake: only the paths it holds exist on the disk.
type existingPaths map[string]bool

func (e existingPaths) Exists(_ context.Context, path string) bool {
	return e[path]
}

// A relative path of a container task resolves in the first repository folder of the task where it exists, and the
// container wins over the repositories when it holds the path too. Opening is the only effect checked.
func TestOpenTaskPathOfAContainerTaskResolvesInTheRepoThatHasThePath(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	container := task.WorktreePath
	demoRepo := containerRepoPath(container, "demo", ownWorkspace)
	apiRepo := containerRepoPath(container, "api", "ws-api")
	tests := []struct {
		name     string
		raw      string
		existing existingPaths
		want     string
	}{
		{
			name:     "path only in the second repo resolves to that repo",
			raw:      "src/a.go",
			existing: existingPaths{filepath.Join(apiRepo, "src", "a.go"): true},
			want:     filepath.Join(apiRepo, "src", "a.go"),
		},
		{
			name:     "path only in the first repo resolves to that repo",
			raw:      "src/a.go",
			existing: existingPaths{filepath.Join(demoRepo, "src", "a.go"): true},
			want:     filepath.Join(demoRepo, "src", "a.go"),
		},
		{
			name: "container wins over the repos",
			raw:  "src/a.go",
			existing: existingPaths{
				filepath.Join(container, "src", "a.go"): true,
				filepath.Join(apiRepo, "src", "a.go"):   true,
				filepath.Join(demoRepo, "src", "a.go"):  true,
			},
			want: filepath.Join(container, "src", "a.go"),
		},
		{
			name:     "path in none keeps the container-relative result",
			raw:      "src/a.go",
			existing: existingPaths{},
			want:     filepath.Join(container, "src", "a.go"),
		},
		{
			name:     "position suffix is dropped before the lookup",
			raw:      "src/a.go:4",
			existing: existingPaths{filepath.Join(apiRepo, "src", "a.go"): true},
			want:     filepath.Join(apiRepo, "src", "a.go"),
		},
		{
			name:     "absolute path is opened as is",
			raw:      "/abs/src/a.go",
			existing: existingPaths{filepath.Join(apiRepo, "abs", "src", "a.go"): true},
			want:     filepath.FromSlash("/abs/src/a.go"),
		},
		{
			name:     "home path is opened as is",
			raw:      "~/src/a.go",
			existing: existingPaths{filepath.Join(apiRepo, "src", "a.go"): true},
			want:     filepath.Join("/home/me", "src", "a.go"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opener := &fakeOpener{}
			uc := application.NewOpenTaskPath(multiProjectLifecycle(repo, projects), opener, "/home/me")
			uc.SetPathExistence(tt.existing)

			err := uc.Execute(context.Background(), task.ID, tt.raw)

			require.NoError(t, err)
			assert.Equal(t, []string{tt.want}, opener.opened)
		})
	}
}

// A single-project task keeps resolving against its own worktree, even when the same relative path exists in another
// project's folder: there is no container and no other repository of the task.
func TestOpenTaskPathOfASingleProjectTaskIsUnchanged(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	base := filepath.Join(task.WorktreePath, "src", "a.go")
	tests := []struct {
		name     string
		existing existingPaths
	}{
		{name: "path missing everywhere", existing: existingPaths{}},
		{name: "path present in the other project folder", existing: existingPaths{filepath.Join("/repos/api", "src", "a.go"): true}},
		{name: "path present in the worktree", existing: existingPaths{base: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lifecycle, _ := newLifecycle(newFakeRepository(task))
			opener := &fakeOpener{}
			uc := application.NewOpenTaskPath(lifecycle, opener, "/home/me")
			uc.SetPathExistence(tt.existing)

			err := uc.Execute(context.Background(), task.ID, "src/a.go")

			require.NoError(t, err)
			assert.Equal(t, []string{base}, opener.opened)
		})
	}
}
