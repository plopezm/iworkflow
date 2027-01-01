package tasks_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
)

// The module wires the attachments end to end: an image given at creation is stored on disk, listed
// with its URL, served by the download handler, and removed with its task.
func TestModuleStoresServesAndRemovesAttachments(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/attachments")
	attachmentsDir := t.TempDir()
	module := newModuleIn(t, repo, attachmentsDir)
	ctx := context.Background()

	input := models.NewTask{WorkspaceID: workspaceID, Title: "con foto", Prompt: "mira la foto", Attachments: []models.FileAttachment{storageImage("image/png")}}
	created, err := module.Create.Execute(ctx, input)
	require.NoError(t, err)

	listed, err := module.ListAttachments.Execute(ctx, created.Task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "image/png", listed[0].MimeType)

	router := chi.NewRouter()
	router.Get(inbound.AttachmentRoute, module.Attachments.Serve)
	response := serve(router, created.Task.ID.String(), listed[0].ID)
	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, storageBytes, response.Body.Bytes())

	require.NoError(t, module.Delete.Execute(ctx, created.Task.ID))
	afterDelete, err := module.ListAttachments.Execute(ctx, created.Task.ID)
	require.NoError(t, err)
	assert.Empty(t, afterDelete, "the metadata goes with the task")
	assert.NoFileExists(t, filepath.Join(attachmentsDir, listed[0].Path), "the image file goes with the task")
}

// The file editor reads and saves a file of the worktree of an open task; the change is committed in it.
func TestModuleReadsAndSavesWorktreeFilesOfAnOpenTask(t *testing.T) {
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/files")
	module := newModule(t, repo)
	ctx := context.Background()
	worktree := newGitRepository(t)
	require.NoError(t, os.MkdirAll(filepath.Join(worktree, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "src", "a.rs"), []byte("fn a() {}\n"), 0o644))
	gitCmd(t, worktree, "add", ".")
	gitCmd(t, worktree, "commit", "-q", "-m", "add a.rs")
	task := newTask(t, workspaceID, "abierta", models.StatusIdle)
	task.WorktreePath = worktree
	insertTask(t, repo, task)

	loaded, err := module.GetFile.Execute(ctx, task.ID, "src/a.rs")
	require.NoError(t, err)
	committed, err := module.SaveFile.Execute(ctx, task.ID, "src/a.rs", "fn b() {}\n", models.FileVersion(loaded.Content), "")
	require.NoError(t, err)
	file, err := module.GetFile.Execute(ctx, task.ID, "src/a.rs")

	require.NoError(t, err)
	assert.True(t, committed)
	assert.Equal(t, "fn b() {}\n", file.Content)
	assert.Equal(t, "edit src/a.rs from diff view", gitCmd(t, worktree, "log", "-1", "--format=%s"))
}

// A save over a change the agent made after the editor loaded the file is refused: the file keeps the agent's change, and
// the history and the status of the worktree are the same as before the save.
func TestModuleRefusesASaveOverAnAgentChangeAndKeepsTheGitHistory(t *testing.T) {
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/files-conflict")
	module := newModule(t, repo)
	ctx := context.Background()
	worktree := newGitRepository(t)
	require.NoError(t, os.MkdirAll(filepath.Join(worktree, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "src", "a.rs"), []byte("fn a() {}\n"), 0o644))
	gitCmd(t, worktree, "add", ".")
	gitCmd(t, worktree, "commit", "-q", "-m", "add a.rs")
	task := newTask(t, workspaceID, "abierta", models.StatusIdle)
	task.WorktreePath = worktree
	insertTask(t, repo, task)
	loaded, err := module.GetFile.Execute(ctx, task.ID, "src/a.rs")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "src", "a.rs"), []byte("fn agente() {}\n"), 0o644))
	historyBefore := gitCmd(t, worktree, "log", "--format=%H")
	statusBefore := gitCmd(t, worktree, "status", "--porcelain")

	committed, err := module.SaveFile.Execute(ctx, task.ID, "src/a.rs", "fn borrador() {}\n", models.FileVersion(loaded.Content), "")

	require.ErrorIs(t, err, werrors.FileConflict(""))
	assert.False(t, committed)
	disk, readErr := os.ReadFile(filepath.Join(worktree, "src", "a.rs"))
	require.NoError(t, readErr)
	assert.Equal(t, "fn agente() {}\n", string(disk), "the agent's change is not overwritten")
	assert.Equal(t, historyBefore, gitCmd(t, worktree, "log", "--format=%H"), "no commit was made")
	assert.Equal(t, statusBefore, gitCmd(t, worktree, "status", "--porcelain"), "the agent's change is still the only change")
}
