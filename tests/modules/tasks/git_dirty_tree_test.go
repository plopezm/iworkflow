package tasks_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DirtyTree tells whether the repository has uncommitted changes to tracked files: only committed code reaches a node,
// so those are what the task form warns about. Untracked files do not count, and the call never changes the repository.
func TestDirtyTreeReportsOnlyUncommittedTrackedChanges(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, repo string)
		want   bool
	}{
		{
			name:   "a clean repository is not dirty",
			change: func(*testing.T, string) {},
			want:   false,
		},
		{
			name: "a modified tracked file is dirty",
			change: func(t *testing.T, repo string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("cambio\n"), 0o644))
			},
			want: true,
		},
		{
			name: "a staged change is dirty",
			change: func(t *testing.T, repo string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("cambio\n"), 0o644))
				gitCmd(t, repo, "add", "README.md")
			},
			want: true,
		},
		{
			name: "an untracked file alone is not dirty",
			change: func(t *testing.T, repo string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(repo, "nuevo.txt"), []byte("nuevo\n"), 0o644))
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newGitRepository(t)
			adapter, _ := newAdapter(t)
			tc.change(t, repo)
			before := gitCmd(t, repo, "status", "--porcelain", "--untracked-files=all")

			dirty, err := adapter.DirtyTree(bg(), repo)

			require.NoError(t, err)
			assert.Equal(t, tc.want, dirty)
			assert.Equal(t, before, gitCmd(t, repo, "status", "--porcelain", "--untracked-files=all"), "the check leaves the repository as it was")
		})
	}
}

// A folder that is not a repository cannot be checked: the call fails rather than reporting it clean.
func TestDirtyTreeFailsOutsideARepository(t *testing.T) {
	isolateGit(t)
	adapter, _ := newAdapter(t)

	_, err := adapter.DirtyTree(bg(), realDir(t, t.TempDir()))

	require.Error(t, err)
}
