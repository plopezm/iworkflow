package application_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// linkWorktree reads the files of the task the way the file panel does: a rel is readable only when it is listed. Every
// read is recorded, so a test can check what was offered to the reader.
type linkWorktree struct {
	readable map[string]bool
	reads    []string
}

func (f *linkWorktree) Execute(_ context.Context, _ models.TaskID, rel string) (models.TaskFileContent, error) {
	f.reads = append(f.reads, rel)
	if f.readable[rel] {
		return models.TaskFileContent{Path: rel, Content: "x"}, nil
	}
	return models.TaskFileContent{}, werrors.FileNotEditable(rel)
}

// linkRelated reads the files of the related workspaces. A read is root|rel, and only the listed pairs are readable.
type linkRelated struct {
	readable map[string]bool
	reads    []string
}

func (f *linkRelated) Read(_ context.Context, root string, rel string) (models.TaskFileContent, error) {
	key := root + "|" + rel
	f.reads = append(f.reads, key)
	if f.readable[key] {
		return models.TaskFileContent{Path: rel, Content: "x"}, nil
	}
	return models.TaskFileContent{}, werrors.FileNotEditable(rel)
}

// Write is never reached by the use case: a link only reads.
func (f *linkRelated) Write(_ context.Context, _ string, _ string, _ string) error {
	return nil
}

var _ outbound.TaskFile = (*linkRelated)(nil)

// readableSet lists the given values as a set.
func readableSet(values ...string) map[string]bool {
	set := map[string]bool{}
	for _, value := range values {
		set[value] = true
	}
	return set
}

// linkUseCase builds the use case over the fakes. relatedIDs are the related workspaces of task.
func linkUseCase(lifecycle *application.TaskLifecycle, task models.Task, own *linkWorktree, related *linkRelated, relatedIDs ...string) *application.OpenTaskFileLink {
	store := newFakeRelatedProjects()
	store.stored[task.ID.String()] = relatedIDs
	list := application.NewListTaskRelatedProjects(store, relatedWorkspaces())
	return application.NewOpenTaskFileLink(lifecycle, own, related, list, "/home/me")
}

func singleLifecycle(task models.Task) *application.TaskLifecycle {
	return application.NewTaskLifecycle(newFakeRepository(task), &fakePublisher{}, relatedWorkspaces(), clock)
}

func TestOpenTaskFileLinkResolvesWhatThePanelCanShow(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	tests := []struct {
		name     string
		raw      string
		readable []string
		want     models.TaskFileLink
		wantOK   bool
	}{
		{name: "relative path of the worktree with a line", raw: "src/a.go:12", readable: []string{"src/a.go"}, want: models.TaskFileLink{Path: "src/a.go", Line: 12}, wantOK: true},
		{name: "line and column keep the line", raw: "src/a.go:12:4", readable: []string{"src/a.go"}, want: models.TaskFileLink{Path: "src/a.go", Line: 12}, wantOK: true},
		{name: "relative path without a line", raw: "README.md", readable: []string{"README.md"}, want: models.TaskFileLink{Path: "README.md"}, wantOK: true},
		{name: "dot path of the worktree", raw: "./src/a.go:5", readable: []string{"src/a.go"}, want: models.TaskFileLink{Path: "src/a.go", Line: 5}, wantOK: true},
		{name: "absolute path inside the worktree", raw: filepath.Join(task.WorktreePath, "src", "a.go") + ":3", readable: []string{"src/a.go"}, want: models.TaskFileLink{Path: "src/a.go", Line: 3}, wantOK: true},
		{name: "a file the panel cannot read is not shown", raw: "bin/app:1", wantOK: false},
		{name: "a directory is not shown", raw: "src", wantOK: false},
		{name: "a path that escapes the worktree is not read", raw: "../../etc/passwd", readable: []string{"../../etc/passwd"}, wantOK: false},
		{name: "an absolute path outside every root is not read", raw: "/etc/hostname", readable: []string{"/etc/hostname"}, wantOK: false},
		{name: "the home folder is outside the worktree", raw: "~/notas/a.md", readable: []string{"notas/a.md"}, wantOK: false},
		{name: "a program is never opened from the chat", raw: "run.sh", readable: []string{"run.sh"}, wantOK: false},
		{name: "an empty path is not shown", raw: "  ", wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			own := &linkWorktree{readable: readableSet(tc.readable...)}
			related := &linkRelated{readable: map[string]bool{}}
			uc := linkUseCase(singleLifecycle(task), task, own, related)

			link, ok := uc.Execute(context.Background(), task.ID, tc.raw)

			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, tc.want, link)
			}
			assert.Empty(t, related.reads, "a path of the worktree never reads a related project")
			for _, rel := range own.reads {
				assert.NotContains(t, rel, "..", "the panel is only asked for paths inside the task")
			}
		})
	}
}

// Paths outside the worktree and the related projects are never offered to any reader.
func TestOpenTaskFileLinkOffersNothingOutsideItsRoots(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	own := &linkWorktree{readable: readableSet("/etc/hostname")}
	related := &linkRelated{readable: readableSet("/repos/web|a.go")}

	_, ok := linkUseCase(singleLifecycle(task), task, own, related, "ws-api").Execute(context.Background(), task.ID, "/etc/hostname")
	_, okRelated := linkUseCase(singleLifecycle(task), task, own, related, "ws-api").Execute(context.Background(), task.ID, "/repos/web/a.go")

	assert.False(t, ok)
	assert.False(t, okRelated)
	assert.Empty(t, own.reads)
	assert.Empty(t, related.reads)
}

func TestOpenTaskFileLinkWithoutWorktreeIsNotShown(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	own := &linkWorktree{readable: readableSet("src/a.go")}

	_, ok := linkUseCase(singleLifecycle(task), task, own, &linkRelated{}).Execute(context.Background(), task.ID, "src/a.go")

	assert.False(t, ok)
	assert.Empty(t, own.reads)
}

func TestOpenTaskFileLinkUnknownTaskIsNotShown(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	id, err := models.NewTaskID()
	require.NoError(t, err)
	task := newTask(models.StatusRunning)

	_, ok := linkUseCase(lifecycle, task, &linkWorktree{readable: readableSet("a.go")}, &linkRelated{}).Execute(context.Background(), id, "a.go")

	assert.False(t, ok)
}

// A container task keeps one worktree per repository inside its folder: a relative path is looked up in each repository in
// order, and an absolute path is read from the repository that holds it.
func TestOpenTaskFileLinkInAContainerTaskUsesTheRepositoryFolder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		raw      func(container string) string
		readable []string
		want     models.TaskFileLink
		wantOK   bool
	}{
		{
			name:     "absolute path inside an extra repository",
			raw:      func(container string) string { return container + "/" + apiFolder + "/src/a.rs:7" },
			readable: []string{apiFolder + "/src/a.rs"},
			want:     models.TaskFileLink{Path: apiFolder + "/src/a.rs", Line: 7},
			wantOK:   true,
		},
		{
			name:     "relative path is found in the repository that holds it",
			raw:      func(string) string { return "src/a.rs" },
			readable: []string{apiFolder + "/src/a.rs"},
			want:     models.TaskFileLink{Path: apiFolder + "/src/a.rs"},
			wantOK:   true,
		},
		{
			name:     "a file of the container outside every repository is not shown",
			raw:      func(container string) string { return container + "/notes.md" },
			readable: []string{"notes.md"},
			wantOK:   false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task, repo, projects := multiProjectTask(t, models.StatusRunning)
			lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, relatedWorkspaces(), clock)
			lifecycle.SetTaskProjects(projects)
			own := &linkWorktree{readable: readableSet(tc.readable...)}

			link, ok := linkUseCase(lifecycle, task, own, &linkRelated{}).Execute(context.Background(), task.ID, tc.raw(task.WorktreePath))

			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, tc.want, link)
			}
		})
	}
}

// A file of a related project is read from the root of that workspace, and the link names the workspace.
func TestOpenTaskFileLinkOfARelatedProjectNamesTheWorkspace(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	related := &linkRelated{readable: readableSet("/repos/api|pkg/x.go")}

	link, ok := linkUseCase(singleLifecycle(task), task, &linkWorktree{}, related, "ws-api").Execute(context.Background(), task.ID, "/repos/api/pkg/x.go:2")

	require.True(t, ok)
	assert.Equal(t, models.TaskFileLink{WorkspaceID: "ws-api", Path: "pkg/x.go", Line: 2}, link)
	assert.Equal(t, []string{"/repos/api|pkg/x.go"}, related.reads)
}

// A workspace that is not related to the task is never read, even when the path names a real file of it.
func TestOpenTaskFileLinkNeverReadsAnUnrelatedWorkspace(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	related := &linkRelated{readable: readableSet("/repos/web|pkg/x.go")}

	_, ok := linkUseCase(singleLifecycle(task), task, &linkWorktree{}, related, "ws-api").Execute(context.Background(), task.ID, "/repos/web/pkg/x.go")

	assert.False(t, ok)
	assert.Empty(t, related.reads)
}

// A failing list of related projects only takes the related roots away: the worktree still answers.
func TestOpenTaskFileLinkKeepsTheWorktreeWhenTheRelatedListFails(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	failing := newFakeRelatedProjects()
	failing.failList = true
	own := &linkWorktree{readable: readableSet("src/a.go")}
	uc := application.NewOpenTaskFileLink(singleLifecycle(task), own, &linkRelated{}, application.NewListTaskRelatedProjects(failing, relatedWorkspaces()), "/home/me")

	link, ok := uc.Execute(context.Background(), task.ID, "src/a.go:9")

	require.True(t, ok)
	assert.Equal(t, models.TaskFileLink{Path: "src/a.go", Line: 9}, link)
}

// A task that runs on an irelay node is read through the node, with the node's own worktree path: the link names the file
// the panel shows, and a file the node cannot read as text is not shown.
func TestOpenTaskFileLinkOfANodeTaskReadsThroughTheNode(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	tests := []struct {
		name    string
		readErr error
		wantOK  bool
	}{
		{name: "a text file of the node is shown", wantOK: true},
		{name: "a file the node refuses is not shown", readErr: werrors.FileNotEditable("src/a.go"), wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			nodeFiles := &fakeNodeFiles{content: models.TaskFileContent{Path: "src/a.go", Content: "x"}, readErr: tc.readErr}
			getFile := application.NewGetTaskFile(singleLifecycle(task), &fakeTaskFiles{})
			getFile.SetNodeFiles(nodeFiles)
			uc := application.NewOpenTaskFileLink(singleLifecycle(task), getFile, &linkRelated{}, application.NewListTaskRelatedProjects(newFakeRelatedProjects(), relatedWorkspaces()), "/home/me")

			link, ok := uc.Execute(context.Background(), task.ID, "src/a.go:4")

			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, models.TaskFileLink{Path: "src/a.go", Line: 4}, link)
			}
			require.NotEmpty(t, nodeFiles.reads)
			assert.Equal(t, []string{"node-1|" + task.WorktreePath + "|src/a.go"}, nodeFiles.reads)
		})
	}
}
