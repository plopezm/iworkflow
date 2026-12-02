package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// IsRelativeOpenPath is the classification ResolveOpenPath applies: a path that is neither absolute nor a ~ path is
// resolved against a worktree.
func TestIsRelativeOpenPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "src/a.go", want: true},
		{raw: "src/a.go:4:2", want: true},
		{raw: "  src/a.go  ", want: true},
		{raw: "/etc/hosts", want: false},
		{raw: "~", want: false},
		{raw: "~/notes.md", want: false},
		{raw: `~\notes.md`, want: false},
		{raw: "~:4", want: false},
		{raw: "", want: false},
		{raw: ":4", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, models.IsRelativeOpenPath(tt.raw))
		})
	}
}

// A path is relative exactly when ResolveOpenPath resolves it against the worktree: it fails with no worktree and lands
// inside the worktree when there is one.
func TestIsRelativeOpenPathAgreesWithResolveOpenPath(t *testing.T) {
	t.Parallel()
	raws := []string{"src/a.go", "src/a.go:4", "/etc/hosts", "~", "~/x", `~\x`, "~:4", ":4", "", "  ", "a/../b"}
	for _, raw := range raws {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			const worktree = "/wt/task"
			resolved, err := models.ResolveOpenPath(raw, worktree, "/home/me")
			if !models.IsRelativeOpenPath(raw) {
				return
			}
			require.NoError(t, err)
			assert.True(t, strings.HasPrefix(resolved, worktree+"/"), resolved)
			_, noWorktreeErr := models.ResolveOpenPath(raw, "", "/home/me")
			assert.Error(t, noWorktreeErr)
		})
	}
}
