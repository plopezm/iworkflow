package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
)

// TestFolderRootNameNamesTheRootThatConfinesTheFolder: a folder under the bot's directory is named by it; a folder under an
// assigned workspace is named by the workspace, so the ignore-rules note does not point at the bot's directory.
func TestFolderRootNameNamesTheRootThatConfinesTheFolder(t *testing.T) {
	botDir := realDir(t)
	workspace := realDir(t)
	access := fileAccess{actor: "b1", roots: func(context.Context, string) (string, error) { return botDir, nil }}

	assert.Equal(t, "the bot's directory", folderRootName(context.Background(), access, botDir))
	assert.Equal(t, "the workspace", folderRootName(context.Background(), access, workspace))
}

// TestFolderNotesNameTheRootTheIgnoreRulesComeFrom: a repository above the folder's root is not read, and the note says which
// root the ignore rules come from.
func TestFolderNotesNameTheRootTheIgnoreRulesComeFrom(t *testing.T) {
	outer := realDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(outer, ".git"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(outer, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600))
	workspace := filepath.Join(outer, "ws")
	docs := filepath.Join(workspace, "docs")
	require.NoError(t, os.MkdirAll(docs, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(docs, "a.md"), []byte("alpha"), 0o600))

	_, report, err := folderFiles(context.Background(), workspace, docs, "the workspace")
	require.NoError(t, err)
	notes := strings.Join(englishNotes(report.notes()), "\n")
	assert.Contains(t, notes, "a git repository above the workspace is not read: only the .gitignore files inside the workspace apply")
	assert.NotContains(t, notes, "bot's directory")
}

// The notes of a folder are codes, so the card translates them; the model's tool text keeps the English words it always read.
func TestFolderNotesAreCodesAndTheModelTextStaysEnglish(t *testing.T) {
	report := folderReport{protected: 2, binary: 1, large: 3, other: 1, cutFiles: true}

	assert.Equal(t, []application.KnowledgeNote{
		{Code: application.NoteProtectedLeft, Count: 2},
		{Code: application.NoteBinaryLeft, Count: 1},
		{Code: application.NoteLargeLeft, Count: 3, Limit: int(maxKnowledgeFileBytes >> 10)},
		{Code: application.NoteOtherLeft, Count: 1},
		{Code: application.NoteFilesLimit, Limit: maxKnowledgeFolderFiles},
	}, report.notes())
	assert.Equal(t, []string{
		"2 protected files left out",
		"1 binary or non-UTF-8 files left out",
		fmt.Sprintf("%d files over %d KiB left out", 3, maxKnowledgeFileBytes>>10),
		"1 links and special files left out",
		fmt.Sprintf("only the first %d files were read", maxKnowledgeFolderFiles),
	}, englishNotes(report.notes()))
}
