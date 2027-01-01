package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// demoFolder and apiFolder are the folders of the repositories of a container: the workspace name and its short ID.
var (
	demoFolder = models.WorkspaceDirName("demo", ownWorkspace)
	apiFolder  = models.WorkspaceDirName("api", "ws-api")
)

// readRecordingFiles is the file port of the multi-project tests: writes are recorded by fakeTaskFiles, and the reads
// are recorded here with the root they were read from.
type readRecordingFiles struct {
	fakeTaskFiles
	reads []string
}

func (f *readRecordingFiles) Read(ctx context.Context, root string, rel string) (models.TaskFileContent, error) {
	f.reads = append(f.reads, root+"|"+rel)
	return f.fakeTaskFiles.Read(ctx, root, rel)
}

// A file of a container task is routed by its first segment: the folder of a repository of the task. The write and
// the commit both happen inside that repository, and the path is relative to it.
func TestSaveTaskFileOfAContainerTaskWritesAndCommitsInTheRepoOfTheFirstSegment(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		rel        string
		folder     string
		wantInside string
	}{
		{name: "primary repository", rel: demoFolder + "/src/a.rs", folder: demoFolder, wantInside: "src/a.rs"},
		{name: "extra repository", rel: apiFolder + "/src/a.rs", folder: apiFolder, wantInside: "src/a.rs"},
		{name: "file at the root of the repository", rel: apiFolder + "/a.rs", folder: apiFolder, wantInside: "a.rs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			task, repo, projects := multiProjectTask(t, models.StatusRunning)
			repoPath := task.WorktreePath + "/" + tt.folder
			files := &fakeTaskFiles{}
			committer := &fakeCommitter{committed: true}

			committed, err := application.NewSaveTaskFile(multiProjectLifecycle(repo, projects), files, committer).Execute(context.Background(), task.ID, tt.rel, "fn b() {}", models.FileVersion(""), "")

			require.NoError(t, err)
			assert.True(t, committed)
			assert.Equal(t, []string{repoPath + "|" + tt.wantInside + "|fn b() {}"}, files.writes)
			assert.Equal(t, []string{repoPath + "|edit " + tt.wantInside + " from diff view"}, committer.commits)
		})
	}
}

// A first segment that is no repository of the task is the invalid-path error, and nothing is written or committed.
func TestSaveTaskFileOfAContainerTaskRejectsAnUnknownRepoFolder(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"web/src/a.rs", "demo/src/a.rs", demoFolder, demoFolder + "/", "../" + demoFolder + "/a.rs", "/" + demoFolder + "/a.rs"} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			task, repo, projects := multiProjectTask(t, models.StatusRunning)
			files := &fakeTaskFiles{}
			committer := &fakeCommitter{committed: true}

			_, err := application.NewSaveTaskFile(multiProjectLifecycle(repo, projects), files, committer).Execute(context.Background(), task.ID, rel, "x", models.FileVersion(""), "")

			require.Equal(t, werrors.InvalidFilePath(rel), err)
			assert.Empty(t, files.writes)
			assert.Empty(t, committer.commits)
		})
	}
}

// Reads follow the same routing: the file is read from the repository of its first segment.
func TestGetTaskFileOfAContainerTaskReadsFromTheRepoOfTheFirstSegment(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	apiPath := containerRepoPath(task.WorktreePath, "api", "ws-api")
	files := &readRecordingFiles{}

	_, err := application.NewGetTaskFile(multiProjectLifecycle(repo, projects), files).Execute(context.Background(), task.ID, apiFolder+"/x.rs")

	require.NoError(t, err)
	assert.Equal(t, []string{apiPath + "|x.rs"}, files.reads)
}

func TestGetTaskFileOfAContainerTaskRejectsAnUnknownRepoFolder(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	files := &readRecordingFiles{}

	_, err := application.NewGetTaskFile(multiProjectLifecycle(repo, projects), files).Execute(context.Background(), task.ID, "web/x.rs")

	require.Equal(t, werrors.InvalidFilePath("web/x.rs"), err)
	assert.Empty(t, files.reads)
}

// Pin: a single-project task keeps its worktree as the root and the path as given, for writes and reads.
func TestTaskFilesOfASingleProjectTaskAreUnchanged(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	repo := newFakeRepository(task)
	files := &readRecordingFiles{}
	committer := &fakeCommitter{committed: true}
	lifecycle, _ := newLifecycle(repo)

	_, err := application.NewSaveTaskFile(lifecycle, files, committer).Execute(context.Background(), task.ID, "demo/src/a.rs", "x", models.FileVersion(""), "")
	require.NoError(t, err)
	_, err = application.NewGetTaskFile(lifecycle, files).Execute(context.Background(), task.ID, "demo/src/a.rs")
	require.NoError(t, err)

	assert.Equal(t, []string{task.WorktreePath + "|demo/src/a.rs|x"}, files.writes)
	assert.Equal(t, []string{task.WorktreePath + "|edit demo/src/a.rs from diff view"}, committer.commits)
	// The save reads the file it checks before it writes, then the get reads it: both resolve to the same path.
	assert.Equal(t, []string{task.WorktreePath + "|demo/src/a.rs", task.WorktreePath + "|demo/src/a.rs"}, files.reads)
}
