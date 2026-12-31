package storage_test

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/storage"
)

// A file of any type is stored under its attachment id. The name it came with never becomes a path: only a short,
// letters-and-digits extension of it is kept, so a tool can still open the file by its kind.
func TestSaveStoresAFileUnderItsIDAndKeepsOnlyASafeExtension(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		name          string
		wantExtension string
	}{
		"markdown":                   {name: "notas.md", wantExtension: "md"},
		"upper case pdf":             {name: "Manual.PDF", wantExtension: "pdf"},
		"no extension":               {name: "README", wantExtension: "bin"},
		"traversal in the name":      {name: "../../escape.md", wantExtension: "md"},
		"markup in the extension":    {name: "x.<b>", wantExtension: "b"},
		"extension with a separator": {name: "x.p/df", wantExtension: "bin"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			adapter, err := storage.NewFsAttachmentStorage(filepath.Join(dir, "attachments"))
			require.NoError(t, err)
			taskID := models.TaskIDFromUUID(uuid.New())
			attachmentID := uuid.NewString()
			file := models.FileAttachment{Name: test.name, MimeType: "text/plain; charset=utf-8", Data: base64.StdEncoding.EncodeToString([]byte("# hola"))}

			relative, err := adapter.Save(context.Background(), taskID, attachmentID, file)

			require.NoError(t, err)
			assert.Equal(t, filepath.Join(taskID.String(), attachmentID+"."+test.wantExtension), relative)
			content, err := os.ReadFile(filepath.Join(dir, "attachments", relative))
			require.NoError(t, err)
			assert.Equal(t, "# hola", string(content))
			assert.NoFileExists(t, filepath.Join(dir, "escape.md"), "a name never reaches a path outside the task folder")
		})
	}
}

// The absolute path of a stored file is the storage folder joined with its relative path, and a path that leaves the
// folder has none.
func TestAbsolutePathJoinsTheStorageFolderAndRefusesEscapes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	adapter, err := storage.NewFsAttachmentStorage(dir)
	require.NoError(t, err)

	absolute, err := adapter.AbsolutePath("task-1/att.md")

	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "task-1", "att.md"), absolute)
	_, err = adapter.AbsolutePath("../outside.md")
	require.Error(t, err)
	_, err = adapter.AbsolutePath("")
	require.Error(t, err)
}
