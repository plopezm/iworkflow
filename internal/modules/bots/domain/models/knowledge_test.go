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
