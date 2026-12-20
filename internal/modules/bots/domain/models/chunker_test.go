package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

func TestChunkTextEmptyTextHasNoChunks(t *testing.T) {
	for _, text := range []string{"", "   ", "\n\n  \n\t"} {
		chunks, err := models.ChunkText(text, models.ChunkOptions{MaxChars: 20, Overlap: 0})
		require.NoError(t, err)
		assert.Empty(t, chunks, "text %q", text)
	}
}

func TestChunkTextShortTextIsOneChunk(t *testing.T) {
	chunks, err := models.ChunkText("Hola mundo", models.DefaultChunkOptions())
	require.NoError(t, err)
	assert.Equal(t, []string{"Hola mundo"}, chunks)
}

func TestChunkTextPacksParagraphsUpToTheLimit(t *testing.T) {
	text := "aaaa aaaa\n\nbbbb bbbb\n\ncccc cccc"
	chunks, err := models.ChunkText(text, models.ChunkOptions{MaxChars: 20, Overlap: 0})
	require.NoError(t, err)
	assert.Equal(t, []string{"aaaa aaaa\n\nbbbb bbbb", "cccc cccc"}, chunks)
}

func TestChunkTextSplitsLongParagraphsWithOverlap(t *testing.T) {
	chunks, err := models.ChunkText("abcdefghijklmnopqrstuvwxyz", models.ChunkOptions{MaxChars: 10, Overlap: 3})
	require.NoError(t, err)
	assert.Equal(t, []string{"abcdefghij", "hijklmnopq", "opqrstuvwx", "vwxyz"}, chunks)
	for i := 0; i+1 < len(chunks); i++ {
		assert.Equal(t, chunks[i][len(chunks[i])-3:], chunks[i+1][:3], "chunks %d and %d share the overlap", i, i+1)
	}
}

func TestChunkTextNormalizesLineEndings(t *testing.T) {
	chunks, err := models.ChunkText("uno\r\n\r\ndos", models.ChunkOptions{MaxChars: 100})
	require.NoError(t, err)
	assert.Equal(t, []string{"uno\n\ndos"}, chunks)
}

func TestChunkTextNeverExceedsTheLimitAndIsDeterministic(t *testing.T) {
	text := strings.Repeat("palabra de prueba ", 200) + "\n\n" + strings.Repeat("ñandú ", 150)
	opts := models.ChunkOptions{MaxChars: 64, Overlap: 8}
	first, err := models.ChunkText(text, opts)
	require.NoError(t, err)
	second, err := models.ChunkText(text, opts)
	require.NoError(t, err)
	assert.Equal(t, first, second)
	for _, chunk := range first {
		assert.LessOrEqual(t, len([]rune(chunk)), 64)
	}
}

func TestChunkTextRejectsImpossibleOptions(t *testing.T) {
	for _, opts := range []models.ChunkOptions{
		{MaxChars: 0, Overlap: 0},
		{MaxChars: 10, Overlap: 10},
		{MaxChars: 10, Overlap: -1},
	} {
		_, err := models.ChunkText("texto", opts)
		assert.Error(t, err, "options %+v", opts)
	}
}
