package dto

import (
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The task form takes a file of any type: a markdown note and a PDF are stored next to the images, and the bytes decide
// their type.
func TestTaskFormAcceptsMarkdownAndPDFFiles(t *testing.T) {
	t.Parallel()
	request := multipartRequest(t, map[string]string{"workspace_id": uuid.NewString(), "prompt": "p"}, map[string][]byte{
		"notas.md":   []byte("# notas\n"),
		"manual.pdf": append([]byte("%PDF-1.4\n"), make([]byte, 64)...),
	})
	form, err := ParseTaskForm(httptest.NewRecorder(), request)
	require.NoError(t, err)

	input, _, err := form.ToNewTask()

	require.NoError(t, err)
	require.Len(t, input.Attachments, 2)
	assert.Equal(t, "notas.md", input.Attachments[0].Name)
	assert.Equal(t, "text/plain; charset=utf-8", input.Attachments[0].MimeType)
	assert.Equal(t, "manual.pdf", input.Attachments[1].Name)
	assert.Equal(t, "application/pdf", input.Attachments[1].MimeType)
}

// The composer is images only: a file in its message is refused by the same rule as before.
func TestComposerMessageStillRefusesHugeImagesWithImageWording(t *testing.T) {
	t.Parallel()
	request := multipartRequest(t, map[string]string{"message": "hola", "mode": "steer"}, map[string][]byte{
		"huge.png": make([]byte, models.MaxImageBytes+1),
	})

	_, err := ParseMessageForm(httptest.NewRecorder(), request)

	require.EqualError(t, err, "huge.png: la imagen supera los 4 MiB")
}

// The JSON API keeps taking images only: a file that is not an image is refused there.
func TestCreateTaskJSONStillRefusesFilesThatAreNotImages(t *testing.T) {
	t.Parallel()
	form := CreateTaskDTO{WorkspaceID: uuid.NewString(), Title: "t", Prompt: "p", Images: []ImageDTO{
		{Name: "notas.md", MimeType: "text/plain; charset=utf-8", Data: "aGk="},
	}}

	_, err := form.ToNewTask()

	require.Error(t, err)
}

// A body over the bound of the form is refused with the wording of the form that was sent: the task form speaks of files,
// the composer keeps its images.
func TestBodyOverTheFormBoundIsRefusedWithTheWordingOfEachForm(t *testing.T) {
	t.Parallel()
	oversized := map[string][]byte{"grande.pdf": make([]byte, maxFormBytes+1)}

	_, err := ParseTaskForm(httptest.NewRecorder(), multipartRequest(t, map[string]string{"workspace_id": uuid.NewString(), "prompt": "p"}, oversized))
	require.ErrorIs(t, err, ErrTaskFormTooLarge)
	assert.EqualError(t, err, "los archivos superan el tamaño máximo del formulario")
	assert.Equal(t, "The files exceed the maximum size of the form", textIn(i18n.En, ErrTaskFormTooLarge))

	_, err = ParseMessageForm(httptest.NewRecorder(), multipartRequest(t, map[string]string{"message": "hola", "mode": "steer"}, oversized))
	require.ErrorIs(t, err, ErrFormTooLarge)
	assert.EqualError(t, err, "las imágenes superan el tamaño máximo del formulario")
}
