package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestWriteProjectFileResolvesRootThenWrites(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{file: models.ProjectFile{Content: "viejo"}}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "a.txt", "hola", models.FileVersion("viejo"), "")

	require.NoError(t, err)
	require.Equal(t, []fileWrite{{root: "/tmp/demo", relative: "a.txt", content: "hola"}}, files.writes)
}

func TestWriteProjectFileStoreErrorIsPropagated(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{err: treeerrors.NotAFile("d")}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "d", "x", models.FileVersion(""), "")

	require.Equal(t, treeerrors.NotAFile("d"), err)
}

// A file that changed after the editor loaded it is not overwritten: the save is refused and nothing is written.
func TestWriteProjectFileRefusesAFileChangedAfterTheEditorLoadedIt(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{file: models.ProjectFile{Content: "agente"}}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "a.txt", "mi borrador", models.FileVersion("original"), "")

	require.ErrorIs(t, err, treeerrors.FileConflict(""))
	var conflict treeerrors.Error
	require.True(t, errors.As(err, &conflict))
	require.Equal(t, models.FileVersion("agente"), conflict.Detail())
	require.Empty(t, files.writes)
}

// A save without the loaded version cannot prove the file is unchanged, so it is refused.
func TestWriteProjectFileWithoutTheLoadedVersionIsRefused(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{file: models.ProjectFile{Content: "same"}}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "a.txt", "mine", "", "")

	require.ErrorIs(t, err, treeerrors.FileConflict(""))
	require.Empty(t, files.writes)
}

// The user chose to overwrite the version the conflict named, and only that version.
func TestWriteProjectFileOverwritesTheVersionTheUserAccepted(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{file: models.ProjectFile{Content: "agente"}}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "a.txt", "mi borrador", models.FileVersion("original"), models.FileVersion("agente"))

	require.NoError(t, err)
	require.Equal(t, []fileWrite{{root: "/tmp/demo", relative: "a.txt", content: "mi borrador"}}, files.writes)
}

// An overwrite of a version that is no longer on disk is refused again.
func TestWriteProjectFileOverwriteOfAnOlderVersionIsRefused(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	files := &fakeFileStore{file: models.ProjectFile{Content: "tercera versión"}}

	err := application.NewWriteProjectFile(roots, files, nil).Execute(context.Background(), anyScope(), "a.txt", "mi borrador", models.FileVersion("original"), models.FileVersion("agente"))

	var conflict treeerrors.Error
	require.True(t, errors.As(err, &conflict))
	require.Equal(t, models.FileVersion("tercera versión"), conflict.Detail())
	require.Empty(t, files.writes)
}
