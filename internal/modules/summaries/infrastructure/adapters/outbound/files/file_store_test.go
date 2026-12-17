package files_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sumerrors "iworkflow/internal/modules/summaries/domain/errors"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/files"
)

func TestFileStoreSavesListsAndReads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "summaries")
	store := files.NewFileStore(dir)
	ctx := context.Background()

	require.NoError(t, store.Save(ctx, "summary-a.md", []byte("# A")))
	require.NoError(t, store.Save(ctx, "summary-a.md", []byte("# A2")), "saving again replaces the file")
	require.NoError(t, store.Save(ctx, "summary-b.md", []byte("# B")))

	list, err := store.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, item := range list {
		assert.NotZero(t, item.CreatedAt)
	}
	data, err := store.Read(ctx, "summary-a.md")
	require.NoError(t, err)
	assert.Equal(t, "# A2", string(data))
}

func TestFileStoreListOfMissingFolderIsEmpty(t *testing.T) {
	store := files.NewFileStore(filepath.Join(t.TempDir(), "missing"))

	list, err := store.List(context.Background())

	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestFileStoreListIgnoresForeignFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub.md"), 0o700))
	store := files.NewFileStore(dir)
	require.NoError(t, store.Save(context.Background(), "summary-a.md", []byte("x")))

	list, err := store.List(context.Background())

	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "summary-a.md", list[0].Name)
}

func TestFileStoreRejectsNamesOutsideTheFolder(t *testing.T) {
	root := t.TempDir()
	store := files.NewFileStore(filepath.Join(root, "summaries"))
	ctx := context.Background()
	require.NoError(t, os.WriteFile(filepath.Join(root, "secret.md"), []byte("secret"), 0o600))

	for _, name := range []string{"../secret.md", "a/b.md", "", "..", "notes.txt", `..\secret.md`} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, store.Save(ctx, name, []byte("x")), sumerrors.ErrInvalidName)
			_, err := store.Read(ctx, name)
			require.ErrorIs(t, err, sumerrors.ErrInvalidName)
		})
	}
	data, err := os.ReadFile(filepath.Join(root, "secret.md"))
	require.NoError(t, err)
	assert.Equal(t, "secret", string(data))
}

func TestFileStoreDeletesOnlyTheNamedSummary(t *testing.T) {
	store := files.NewFileStore(t.TempDir())
	ctx := context.Background()
	require.NoError(t, store.Save(ctx, "summary-a.md", []byte("a")))
	require.NoError(t, store.Save(ctx, "summary-b.md", []byte("b")))

	require.NoError(t, store.Delete(ctx, "summary-a.md"))

	list, err := store.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "summary-b.md", list[0].Name)
	assert.ErrorIs(t, store.Delete(ctx, "summary-a.md"), os.ErrNotExist)
	assert.ErrorIs(t, store.Delete(ctx, "../summary-b.md"), sumerrors.ErrInvalidName)
}
