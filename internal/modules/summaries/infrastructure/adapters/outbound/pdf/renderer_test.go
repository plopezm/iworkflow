package pdf_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/pdf"
)

const sampleMarkdown = `# Work summary

2026-12-01 – 2026-12-07

## Web

### Add login

Finished: 2026-12-03

[PROJ-1](https://jira.example/PROJ-1)

Adds the login form with validation.

### Refactor

Status: In progress

Request: Move code.

_Solution not available._
`

func TestRendererProducesAPDF(t *testing.T) {
	data, err := pdf.NewRenderer().Render(context.Background(), sampleMarkdown)

	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, []byte("%PDF-")), "starts with the PDF header")
	assert.True(t, bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")), "ends with the PDF trailer")
	text := string(data)
	assert.Contains(t, text, "Work summary")
	assert.Contains(t, text, "Add login")
	assert.Contains(t, text, "Adds the login form with validation.")
	assert.Contains(t, text, "https://jira.example/PROJ-1", "the link is clickable")
}

func TestRendererShowsTheWorkspaceAndTheCompletionDate(t *testing.T) {
	data, err := pdf.NewRenderer().Render(context.Background(), sampleMarkdown)

	require.NoError(t, err)
	text := string(data)
	assert.Contains(t, text, "Web", "the workspace heading")
	assert.Contains(t, text, "03 Dec", "the completion date of a finished task")
	assert.Contains(t, text, "2026")
	assert.Contains(t, text, "IN PROGRESS", "an unfinished task says so instead of a date")
	assert.NotContains(t, text, "Finished: 2026-12-03", "the raw tag line is not printed")
}

func TestRendererHandlesAccentsAndLongText(t *testing.T) {
	long := "# Resumen\n\n### Tarea ñandú\n\n" + string(bytes.Repeat([]byte("Implementación sólida. "), 400)) + "\n"

	data, err := pdf.NewRenderer().Render(context.Background(), long)

	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, []byte("%PDF-")))
	assert.Contains(t, string(data), "/Type /Page", "the long text paginates")
}

func TestRendererSurvivesCharactersOutsideTheFont(t *testing.T) {
	data, err := pdf.NewRenderer().Render(context.Background(), "# 日本語 ✓\n\ntext\n")

	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, []byte("%PDF-")))
}

func TestRendererHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := pdf.NewRenderer().Render(ctx, sampleMarkdown)

	require.ErrorIs(t, err, context.Canceled)
}
