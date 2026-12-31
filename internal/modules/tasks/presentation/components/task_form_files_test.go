package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
)

// The create and edit forms take any file: the picker has no accept list, so the browser offers every type.
func TestImagePickerOfTheTaskFormAcceptsAnyFile(t *testing.T) {
	t.Parallel()

	body := renderIn(t, i18n.En, components.ImagePicker())

	assert.Contains(t, body, `name="images" multiple`)
	assert.NotContains(t, body, "accept=", "no accept list: markdown, PDF and the rest are offered too")
	assert.Contains(t, body, `title="Attach files (max. 4 MiB each)"`)
}

// A file that is not an image is shown by its name with a download link, never as a broken thumbnail.
func TestExistingAttachmentsShowsAFileByNameWithoutAThumbnail(t *testing.T) {
	t.Parallel()
	items := []dto.TaskAttachmentDTO{
		{ID: "att-1", Name: "shot.png", URL: "/api/tasks/t1/attachments/att-1", Image: true},
		{ID: "att-2", Name: "notas.md", URL: "/api/tasks/t1/attachments/att-2", MimeType: "text/plain; charset=utf-8"},
	}

	body := renderIn(t, i18n.En, components.ExistingAttachments(items))

	assert.Equal(t, 1, strings.Count(body, "<img"), "only the image is a thumbnail")
	assert.Contains(t, body, `href="/api/tasks/t1/attachments/att-2"`)
	assert.Contains(t, body, `download="notas.md"`)
	assert.Contains(t, body, `value="att-2"`, "the file can be removed like an image")
	assert.Contains(t, body, `aria-label="Remove file notas.md"`)
}

// On the task page a file is listed by name with a download link, and it does not open the lightbox.
func TestTaskAttachmentsListShowsAFileAsADownloadLink(t *testing.T) {
	t.Parallel()
	items := []dto.TaskAttachmentDTO{
		{ID: "att-2", Name: "manual.pdf", URL: "/api/tasks/t1/attachments/att-2", MimeType: "application/pdf"},
	}

	body := renderIn(t, i18n.En, components.TaskAttachmentsList(items, ""))

	assert.NotContains(t, body, "<img")
	assert.NotContains(t, body, "data-image-lightbox")
	assert.Contains(t, body, `href="/api/tasks/t1/attachments/att-2"`)
	assert.Contains(t, body, `download="manual.pdf"`)
	assert.Contains(t, body, "manual.pdf")
	assert.Contains(t, body, `aria-label="Files attached to the task"`)
}
