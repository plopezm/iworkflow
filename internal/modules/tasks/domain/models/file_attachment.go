//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package models

import (
	"fmt"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// MaxAttachmentsPerTask is the most files a task keeps, images and other files together.
const MaxAttachmentsPerTask = MaxImagesPerMessage

// MaxAttachmentBytes is the largest decoded size of one attached file: 4 MiB, as for an image.
const MaxAttachmentBytes = MaxImageBytes

// FileAttachment is a file attached to a task: an image or any other file. Data is base64 encoded. The name comes from
// the browser and is untrusted; the type is the one the bytes sniff to, never the one the browser declared.
type FileAttachment struct {
	Name     string
	MimeType string
	Data     string
}

// IsImage reports whether the file is one of the accepted image types. An image reaches the agent as image content; any
// other file reaches it as a path it can read.
func (f FileAttachment) IsImage() bool {
	return IsAllowedImageMimeType(f.MimeType)
}

// DecodedLen estimates the decoded size of the file from its base64 length.
func (f FileAttachment) DecodedLen() int {
	return decodedBase64Len(f.Data)
}

// Validated checks one attached file and returns it. Any type is accepted: only an empty file, a file without a type and a
// file over the size limit are refused.
func (f FileAttachment) Validated() (FileAttachment, error) {
	if f.MimeType == "" {
		return FileAttachment{}, werrors.InvalidAttachment(f.Name + ": el archivo no tiene tipo")
	}
	if f.Data == "" {
		return FileAttachment{}, werrors.InvalidAttachment(f.Name + ": el archivo está vacío")
	}
	if f.DecodedLen() > MaxAttachmentBytes {
		return FileAttachment{}, werrors.InvalidAttachment(f.Name + ": el archivo supera los 4 MiB")
	}
	return f, nil
}

// ValidateAllFiles checks the files of one task.
func ValidateAllFiles(files []FileAttachment) ([]FileAttachment, error) {
	if len(files) > MaxAttachmentsPerTask {
		return nil, werrors.InvalidAttachment(fmt.Sprintf("máximo %d archivos por tarea", MaxAttachmentsPerTask))
	}
	validated := make([]FileAttachment, 0, len(files))
	for _, file := range files {
		checked, err := file.Validated()
		if err != nil {
			return nil, err
		}
		validated = append(validated, checked)
	}
	return validated, nil
}
