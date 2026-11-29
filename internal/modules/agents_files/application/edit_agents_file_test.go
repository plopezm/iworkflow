package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agents_files/application"
	agentserrors "iworkflow/internal/modules/agents_files/domain/errors"
	"iworkflow/internal/modules/agents_files/domain/limits"
	"iworkflow/internal/modules/agents_files/domain/models"
)

func editableFile(t *testing.T, content string) (models.AgentsFile, *fakeRepository, *fakeStorage) {
	t.Helper()
	id, err := models.NewAgentsFileID()
	require.NoError(t, err)
	storage := newFakeStorage()
	path := "/data/" + id.String() + ".md"
	storage.contents[path] = []byte(content)
	file := models.AgentsFile{ID: id, Description: "Golang", Path: path, CreatedAt: fixedNow}
	return file, newFakeRepository(file), storage
}

func TestReadAgentsFileReturnsTheFileWithItsText(t *testing.T) {
	file, repository, storage := editableFile(t, "# Reglas\n")

	got, err := application.NewReadAgentsFile(repository, storage).Execute(context.Background(), file.ID)

	require.NoError(t, err)
	require.Equal(t, file, got.File)
	require.Equal(t, "# Reglas\n", got.Content)
}

func TestReadAgentsFileReportsAnUnknownIDAndStorageFailures(t *testing.T) {
	file, repository, storage := editableFile(t, "x")
	other, err := models.NewAgentsFileID()
	require.NoError(t, err)

	_, err = application.NewReadAgentsFile(repository, storage).Execute(context.Background(), other)
	require.ErrorIs(t, err, agentserrors.NotFound(""))

	storage.readErr = agentserrors.Storage("boom")
	_, err = application.NewReadAgentsFile(repository, storage).Execute(context.Background(), file.ID)
	require.ErrorIs(t, err, agentserrors.Storage(""))
}

func TestUpdateAgentsFileContentRewritesTheStoredFile(t *testing.T) {
	file, repository, storage := editableFile(t, "viejo")

	err := application.NewUpdateAgentsFileContent(repository, storage).Execute(context.Background(), file.ID, "nuevo\n")

	require.NoError(t, err)
	require.Equal(t, []byte("nuevo\n"), storage.contents[file.Path])
	require.Equal(t, 0, repository.saves, "the reference does not change")
}

func TestUpdateAgentsFileContentRejectsInvalidContentWithoutTouchingTheFile(t *testing.T) {
	cases := map[string]struct {
		content string
		want    error
	}{
		"empty":     {content: "", want: agentserrors.EmptyContent()},
		"too large": {content: strings.Repeat("a", limits.MaxContentBytes+1), want: agentserrors.TooLarge()},
		"not utf-8": {content: "\xff\xfe", want: agentserrors.NotUTF8()},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			file, repository, storage := editableFile(t, "viejo")

			err := application.NewUpdateAgentsFileContent(repository, storage).Execute(context.Background(), file.ID, tc.content)

			require.ErrorIs(t, err, tc.want)
			require.Equal(t, []byte("viejo"), storage.contents[file.Path])
			require.Equal(t, 0, storage.stores)
		})
	}
}

func TestUpdateAgentsFileContentReportsAnUnknownIDAndStorageFailures(t *testing.T) {
	file, repository, storage := editableFile(t, "viejo")
	other, err := models.NewAgentsFileID()
	require.NoError(t, err)

	err = application.NewUpdateAgentsFileContent(repository, storage).Execute(context.Background(), other, "x")
	require.ErrorIs(t, err, agentserrors.NotFound(""))
	require.Equal(t, 0, storage.stores)

	storage.storeErr = agentserrors.Storage("boom")
	err = application.NewUpdateAgentsFileContent(repository, storage).Execute(context.Background(), file.ID, "x")
	require.ErrorIs(t, err, agentserrors.Storage(""))
}
