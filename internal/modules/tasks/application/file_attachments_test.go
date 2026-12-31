package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A file of any type is stored like an image: its metadata is written with its own name and type.
func TestCreateTaskStoresAFileOfAnyType(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	attachments := &fakeAttachments{}
	useCase, _ := createUseCase(repo, &fakeStarter{}, attachments, &fakeStorage{})
	input := newInput("con pdf")
	input.Attachments = []models.FileAttachment{{Name: "manual.pdf", MimeType: "application/pdf", Data: "aGk="}}

	_, err := useCase.Execute(context.Background(), input)

	require.NoError(t, err)
	require.Len(t, attachments.inserted, 1)
	require.Len(t, attachments.inserted[0], 1)
	assert.Equal(t, "manual.pdf", attachments.inserted[0][0].Name)
	assert.Equal(t, "application/pdf", attachments.inserted[0][0].MimeType)
}

// A file that is not an image is named in the first prompt with its absolute path, and its folder becomes one the agent
// may read. The images of the same task still reach the agent as images.
func TestStartTaskNamesFilesByPathAndAddsTheirFolderBesideTheImages(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	notes := models.StoredAttachment{ID: "id-notas", Name: "notas.md", MimeType: "text/plain; charset=utf-8", Path: "t/notas.md", SizeBytes: 3}
	fx.attachments.listed = []models.StoredAttachment{stored("a.png"), notes}

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	prompt := promptOf(t, fx.runtime.sent)
	assert.Equal(t, []models.ImageAttachment{{Name: "a.png", MimeType: "image/png", Data: "data-a.png"}}, prompt.Images)
	assert.Contains(t, prompt.Message, "- notas.md: /adjuntos/t/notas.md")
	require.Len(t, fx.runtime.started, 1)
	assert.Contains(t, fx.runtime.started[0].options.AddDirs, "/adjuntos/"+task.ID.String())
}
