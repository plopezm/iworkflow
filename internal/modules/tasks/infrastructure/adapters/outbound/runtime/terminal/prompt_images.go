//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package terminal

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	imagesFolderSuffix = "-images"
	imageFileMode      = 0o600
	imagesIntro        = "Imágenes adjuntas (ficheros de imagen que debes leer):"
)

// imageExtensions maps the accepted image MIME types to the extension of the file written for them.
var imageExtensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// imagesFolder is the private folder that holds the images attached to the first prompt of the task. It is a sibling
// of the side channel folder, so preparing or discarding the side channel never touches the images.
func (s sideChannel) imagesFolder(taskID models.TaskID) string {
	return filepath.Join(s.dir, taskID.String()+imagesFolderSuffix)
}

// attachImages returns the first prompt as the program receives it. A program started with a command line has no way
// to take an attached image, so each one is written to a private file and the prompt names its path: the text the
// user wrote comes first, followed by one line per image. Without a private folder the images are refused.
func (a *TerminalAgentRuntime) attachImages(taskID models.TaskID, prompt models.PromptCommand) (string, error) {
	if len(prompt.Images) == 0 {
		return prompt.Message, nil
	}
	if a.side.dir == "" {
		return "", werrors.Unsupported(errImagesInTUI)
	}
	images, err := models.ValidateAllImages(prompt.Images)
	if err != nil {
		return "", err
	}
	folder := a.side.imagesFolder(taskID)
	if err := os.RemoveAll(folder); err != nil {
		return "", werrors.Runtime(fmt.Sprintf("no se pudo preparar la carpeta de imágenes: %v", err))
	}
	if err := os.MkdirAll(folder, sideChannelDirMode); err != nil {
		return "", werrors.Runtime(fmt.Sprintf("no se pudo crear la carpeta de imágenes: %v", err))
	}
	var text strings.Builder
	text.WriteString(prompt.Message)
	text.WriteString("\n\n" + imagesIntro)
	for index, image := range images {
		data, err := base64.StdEncoding.DecodeString(image.Data)
		if err != nil {
			_ = os.RemoveAll(folder)
			return "", werrors.InvalidAttachment(image.Name + ": la imagen no es base64 válido")
		}
		path := filepath.Join(folder, fmt.Sprintf("image-%d%s", index+1, imageExtensions[image.MimeType]))
		if err := os.WriteFile(path, data, imageFileMode); err != nil {
			_ = os.RemoveAll(folder)
			return "", werrors.Runtime(fmt.Sprintf("no se pudo escribir la imagen: %v", err))
		}
		text.WriteString("\n" + path)
	}
	return text.String(), nil
}
