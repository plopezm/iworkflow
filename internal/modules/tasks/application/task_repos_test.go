package application_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/application"
)

// The folder of a repository is the base of its worktree path: the first segment a container path names.
func TestTaskRepoFolderIsTheBaseOfItsWorktree(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		worktreePath string
		want         string
	}{
		{name: "container repo folder", worktreePath: "/wt/container/demo-ws-1", want: "demo-ws-1"},
		{name: "single-project worktree", worktreePath: "/wt/task-abc", want: "task-abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := application.TaskRepo{WorktreePath: tt.worktreePath}

			assert.Equal(t, tt.want, repo.Folder())
		})
	}
}
