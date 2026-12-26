package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestKnowledgeToolsetIsListedAndOffByDefault(t *testing.T) {
	assert.Contains(t, models.Toolsets(), models.ToolKnowledge)

	bot, err := models.NewBot("kb", models.BotSpec{Name: "Kb", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/kb"})
	require.NoError(t, err)
	assert.False(t, bot.Has(models.ToolKnowledge), "a new bot has no knowledge toolset")
}

func TestKnowledgeLocatorOfTextIsItsTrimmedName(t *testing.T) {
	got, err := models.KnowledgeLocator(models.KnowledgeText, "  Notas del sprint  ")
	require.NoError(t, err)
	assert.Equal(t, "Notas del sprint", got)

	for _, name := range []string{"", "   ", strings.Repeat("n", 201)} {
		_, err := models.KnowledgeLocator(models.KnowledgeText, name)
		assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge, name)
	}
}

func TestKnowledgeLocatorOfURLIsItsCanonicalWebAddress(t *testing.T) {
	want, ok := models.WebAddress("https://Example.com/docs#intro")
	require.True(t, ok)
	got, err := models.KnowledgeLocator(models.KnowledgeURL, "https://Example.com/docs#intro")
	require.NoError(t, err)
	assert.Equal(t, want, got)

	for _, raw := range []string{"", "ftp://example.com/a", "https://user:secret@example.com/", "not a url"} {
		_, err := models.KnowledgeLocator(models.KnowledgeURL, raw)
		assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge, raw)
	}
}

func TestNewKnowledgeSourceChecksKindAndIDAndLabelsItsSource(t *testing.T) {
	_, err := models.NewKnowledgeSource("src1", models.KnowledgeKind("file"), "a.txt")
	assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge, "files are not a source kind yet")

	_, err = models.NewKnowledgeSource("bad id", models.KnowledgeText, "Notas")
	assert.ErrorIs(t, err, berrors.ErrInvalidID)

	source, err := models.NewKnowledgeSource("src1", models.KnowledgeText, "Notas")
	require.NoError(t, err)
	assert.Equal(t, "src1", source.ID())
	assert.Equal(t, models.KnowledgeText, source.Kind())
	assert.Equal(t, "text: Notas", source.Label())
	assert.Equal(t, "", models.KnowledgeSource{}.Label(), "the zero source is no source")
}

func TestKnowledgeLocatorOfAFileOrFolderIsItsCleanAbsolutePath(t *testing.T) {
	for _, kind := range []models.KnowledgeKind{models.KnowledgeFile, models.KnowledgeFolder} {
		got, err := models.KnowledgeLocator(kind, "/home/u/bot/notes/a.md")
		require.NoError(t, err)
		assert.Equal(t, "/home/u/bot/notes/a.md", got)

		for _, raw := range []string{"", "notes/a.md", "/home/u/../u/a.md", "/home/u/a.md/", "/home/u/a\x00.md"} {
			_, err := models.KnowledgeLocator(kind, raw)
			assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge, raw)
		}
	}
}

func TestKnowledgeLocatorOfAnIssueOrRequestIsIntegrationAndResource(t *testing.T) {
	for _, kind := range []models.KnowledgeKind{models.KnowledgeIssue, models.KnowledgePR} {
		got, err := models.KnowledgeLocator(kind, "github:owner/repo/issue/7")
		require.NoError(t, err)
		assert.Equal(t, "github:owner/repo/issue/7", got)

		for _, raw := range []string{"", "owner/repo/issue/7", "GitHub:owner/repo", "github:", "github:owner repo#7", "github:" + strings.Repeat("a", 300)} {
			_, err := models.KnowledgeLocator(kind, raw)
			assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge, raw)
		}
	}
}

func TestOnlyWebAndIntegrationKindsAreExternal(t *testing.T) {
	assert.True(t, models.KnowledgeURL.External())
	assert.True(t, models.KnowledgeIssue.External())
	assert.True(t, models.KnowledgePR.External())
	assert.False(t, models.KnowledgeText.External())
	assert.False(t, models.KnowledgeFile.External())
	assert.False(t, models.KnowledgeFolder.External())
}
