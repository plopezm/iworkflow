package agent_settings_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/git"
)

func pinPath(commonDir string) string {
	return filepath.Join(commonDir, "gentle-ai", "profile-pin.json")
}

func TestWritesPinFileWithExpectedContent(t *testing.T) {
	root := gitRepo(t)
	profile := profileOf(t, "Claude")
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), root, profile))

	content, err := os.ReadFile(pinPath(filepath.Join(root, ".git")))
	require.NoError(t, err)
	require.Equal(t,
		"{\n  \"kind\": \"gentle-pi.agent_model_profile_pin\",\n  \"version\": 1,\n  \"profile\": \"Claude\"\n}\n",
		string(content))
}

func TestNilProfileRemovesExistingPinFile(t *testing.T) {
	root := gitRepo(t)
	adapter := git.NewProfilePinAdapter()
	require.NoError(t, adapter.Apply(context.Background(), root, profileOf(t, "Claude")))

	require.NoError(t, adapter.Apply(context.Background(), root, nil))

	require.NoFileExists(t, pinPath(filepath.Join(root, ".git")))
}

func TestNilProfileOnMissingPinFileIsNotAnError(t *testing.T) {
	root := gitRepo(t)

	require.NoError(t, git.NewProfilePinAdapter().Apply(context.Background(), root, nil))
}

func TestResolvesCommonDirFromASubfolder(t *testing.T) {
	root := gitRepo(t)
	sub := filepath.Join(root, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))

	require.NoError(t, git.NewProfilePinAdapter().Apply(context.Background(), sub, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(root, ".git")))
}

func TestPinIsSharedByLinkedWorktrees(t *testing.T) {
	root := gitRepo(t)
	worktree := filepath.Join(t.TempDir(), "task-worktree")
	runGit(t, root, "worktree", "add", "-q", "--detach", worktree)
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), worktree, profileOf(t, "Gentleman")))

	require.FileExists(t, pinPath(filepath.Join(root, ".git")))
}

func TestNotARepositoryIsAnIOError(t *testing.T) {
	err := git.NewProfilePinAdapter().Apply(context.Background(), t.TempDir(), (*models.ProfileName)(nil))

	require.Error(t, err)
}

// A multi-project task launches its agent in a container folder that is not a repository itself: the pin goes to the
// common directory of every repository inside it, and removing the pin clears every one of them.
func TestPinOfAContainerIsAppliedToEveryChildRepository(t *testing.T) {
	first, second := gitRepo(t), gitRepo(t)
	container := t.TempDir()
	for name, repo := range map[string]string{"a": first, "b": second} {
		worktree := filepath.Join(container, name)
		runGit(t, repo, "worktree", "add", "-q", "--detach", worktree)
	}
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(first, ".git")))
	require.FileExists(t, pinPath(filepath.Join(second, ".git")))

	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(first, ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(second, ".git")))
}

// A folder that is neither a repository nor holds repositories keeps failing as before.
func TestPinOfAFolderWithoutRepositoriesStillFails(t *testing.T) {
	require.Error(t, git.NewProfilePinAdapter().Apply(context.Background(), t.TempDir(), profileOf(t, "Claude")))
}

// containerOf creates a container folder whose child folders are worktrees of fresh repositories, one per name. It
// returns the container and the repository root behind each child.
func containerOf(t *testing.T, names ...string) (string, map[string]string) {
	t.Helper()
	container := t.TempDir()
	repos := make(map[string]string, len(names))
	for _, name := range names {
		repo := gitRepo(t)
		runGit(t, repo, "worktree", "add", "-q", "--detach", filepath.Join(container, name))
		repos[name] = repo
	}
	return container, repos
}

// Folders inside the container that are not repositories are skipped: only the repository gets the pin.
func TestContainerSkipsFoldersThatAreNotRepositories(t *testing.T) {
	container, repos := containerOf(t, "app")
	require.NoError(t, os.Mkdir(filepath.Join(container, "notes"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(container, "notes", "todo.md"), []byte("x\n"), 0o644))
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
}

// A container with a single child repository pins that repository and clears it again.
func TestContainerWithASingleChildRepositoryPinsIt(t *testing.T) {
	container, repos := containerOf(t, "app")
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Gentleman")))

	require.FileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
}

// A child whose .git is broken must not stop the healthy children: every one of them is pinned and the error names
// the broken child.
func TestPinOfAContainerKeepsGoingPastABrokenChild(t *testing.T) {
	container, repos := containerOf(t, "a-ok", "b-broken", "c-ok")
	require.NoError(t, os.WriteFile(filepath.Join(container, "b-broken", ".git"), []byte("not a gitfile\n"), 0o644))

	err := git.NewProfilePinAdapter().Apply(context.Background(), container, profileOf(t, "Claude"))

	require.ErrorContains(t, err, "b-broken")
	require.FileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.FileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))
}

// A dangling symbolic link inside the container is not a repository and is skipped silently: the healthy children are
// pinned and Apply returns no error.
func TestContainerSkipsADanglingSymlinkSilently(t *testing.T) {
	container, repos := containerOf(t, "app")
	require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "missing"), filepath.Join(container, "gone")))
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(repos["app"], ".git")))
}

// An entry that cannot be inspected (a symbolic link loop fails stat with ELOOP) must not stop its healthy siblings: they
// are pinned and cleared, and the error names the entry that could not be inspected.
func TestContainerEntryThatCannotBeInspectedDoesNotBlockHealthySiblings(t *testing.T) {
	container, repos := containerOf(t, "a-ok", "c-ok")
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-b"), filepath.Join(container, "loop-a")))
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-a"), filepath.Join(container, "loop-b")))
	adapter := git.NewProfilePinAdapter()

	err := adapter.Apply(context.Background(), container, profileOf(t, "Claude"))

	require.ErrorContains(t, err, "loop-a")
	require.FileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.FileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))

	err = adapter.Apply(context.Background(), container, nil)

	require.ErrorContains(t, err, "loop-a")
	require.NoFileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))
}

// A container whose only entry cannot be inspected holds no repository, so Apply reports the inspection error alone. The
// git "not a git repository" error is noise there: the message names the entry and does not repeat git's text. LC_ALL=C
// keeps git's message in English, so the assertion does not depend on the locale of the machine running the tests.
func TestContainerWithOnlyAnUninspectableEntryNamesTheEntry(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	container := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-b"), filepath.Join(container, "loop-a")))
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-a"), filepath.Join(container, "loop-b")))

	err := git.NewProfilePinAdapter().Apply(context.Background(), container, profileOf(t, "Claude"))

	require.ErrorContains(t, err, "loop-a")
	require.NotContains(t, err.Error(), "not a git repository")
}

// A child whose stat fails is neither pinned nor unpinned, because it is unknown whether it is a repository, and Apply
// returns its error. Once the entry is fixed, running the same action again converges: the healthy siblings hold no stale
// pin.
func TestUninspectableChildConvergesOnRerun(t *testing.T) {
	container, repos := containerOf(t, "a-ok", "c-ok")
	adapter := git.NewProfilePinAdapter()
	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-b"), filepath.Join(container, "loop-a")))
	require.NoError(t, os.Symlink(filepath.Join(container, "loop-a"), filepath.Join(container, "loop-b")))

	err := adapter.Apply(context.Background(), container, nil)

	require.ErrorContains(t, err, "loop-a")
	require.NoFileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))

	require.NoError(t, os.Remove(filepath.Join(container, "loop-a")))
	require.NoError(t, os.Remove(filepath.Join(container, "loop-b")))

	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))
}

// Removing the pin also keeps going past a broken child: every healthy repository is cleared and the error names the
// broken child.
func TestRemovalOfAContainerKeepsGoingPastABrokenChild(t *testing.T) {
	container, repos := containerOf(t, "a-ok", "b-broken", "c-ok")
	adapter := git.NewProfilePinAdapter()
	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))
	require.NoError(t, os.WriteFile(filepath.Join(container, "b-broken", ".git"), []byte("not a gitfile\n"), 0o644))

	err := adapter.Apply(context.Background(), container, nil)

	require.ErrorContains(t, err, "b-broken")
	require.NoFileExists(t, pinPath(filepath.Join(repos["a-ok"], ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(repos["c-ok"], ".git")))
}

// A container that cannot be listed fails with its read error, not with an obscure git error. Root and filesystems that
// ignore mode bits still read a folder with mode 000, so the test skips unless a read really fails.
func TestUnreadableContainerFailsWithItsReadError(t *testing.T) {
	container := t.TempDir()
	require.NoError(t, os.Chmod(container, 0o000))
	t.Cleanup(func() {
		require.NoError(t, os.Chmod(container, 0o755))
	})
	if _, err := os.ReadDir(container); err == nil {
		t.Skip("the folder stays readable with mode 000 (root or a filesystem that ignores mode bits)")
	}

	err := git.NewProfilePinAdapter().Apply(context.Background(), container, profileOf(t, "Claude"))

	require.ErrorIs(t, err, fs.ErrPermission)
}

// A child folder that is a symbolic link to a repository is followed, so its repository gets the pin.
func TestSymlinkedChildFolderIsFollowed(t *testing.T) {
	target := gitRepo(t)
	container := t.TempDir()
	require.NoError(t, os.Symlink(target, filepath.Join(container, "linked")))
	adapter := git.NewProfilePinAdapter()

	require.NoError(t, adapter.Apply(context.Background(), container, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(target, ".git")))
	require.NoError(t, adapter.Apply(context.Background(), container, nil))
	require.NoFileExists(t, pinPath(filepath.Join(target, ".git")))
}

// A plain subfolder of a repository belongs to that repository: the pin goes to the enclosing repository even when a
// nested repository sits below the subfolder.
func TestSubfolderOfARepositoryPinsTheEnclosingRepository(t *testing.T) {
	root := gitRepo(t)
	sub := filepath.Join(root, "sub")
	nested := filepath.Join(sub, "nested")
	require.NoError(t, os.MkdirAll(nested, 0o755))
	runGit(t, nested, "init", "-q", "-b", "main")

	require.NoError(t, git.NewProfilePinAdapter().Apply(context.Background(), sub, profileOf(t, "Claude")))

	require.FileExists(t, pinPath(filepath.Join(root, ".git")))
	require.NoFileExists(t, pinPath(filepath.Join(nested, ".git")))
}
