package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A file that is not an image is read by the agent from its folder, so every launch that gives an agent its folders
// (resume and a new session, as the start) allows the folder of the task's attachments. A task with only images
// gets the launch options it always got.

func TestResumeTaskAddsTheAttachmentFolderWhenTheTaskHasAFile(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	fx := newResumeFixture(task)
	fx.related.stored[task.ID.String()] = []string{"ws-api"}
	fx.attachments.listed = []models.StoredAttachment{{ID: "id-notas", Name: "notas.md", MimeType: "text/plain; charset=utf-8", Path: "t/notas.md"}}

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, []string{"/repos/api", "/adjuntos/" + task.ID.String()}, fx.runtime.started[0].options.AddDirs)
}

func TestResumeTaskKeepsItsFoldersWhenTheTaskHasOnlyImages(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	fx := newResumeFixture(task)
	fx.related.stored[task.ID.String()] = []string{"ws-api"}
	fx.attachments.listed = []models.StoredAttachment{stored("a.png")}

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, []string{"/repos/api"}, fx.runtime.started[0].options.AddDirs)
}

func TestNewSessionAddsTheAttachmentFolderWhenTheTaskHasAFile(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.attachments.listed = []models.StoredAttachment{{ID: "id-notas", Name: "notas.md", MimeType: "text/plain; charset=utf-8", Path: "t/notas.md"}}

	require.NoError(t, fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, []string{"/adjuntos/" + task.ID.String()}, fx.runtime.started[0].options.AddDirs)
}

func TestNewSessionKeepsItsFoldersWhenTheTaskHasOnlyImages(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.attachments.listed = []models.StoredAttachment{stored("a.png")}

	require.NoError(t, fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.Empty(t, fx.runtime.started[0].options.AddDirs)
}
