package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/summaries/domain/models"
)

func TestExtractSummaryReturnsTheTrimmedBlock(t *testing.T) {
	t.Parallel()
	text := "I finished the work.\n\n<task_summary>\n- Adds the login form\n- Wires the session\n</task_summary>"

	got, ok := models.ExtractSummary(text)

	assert.True(t, ok)
	assert.Equal(t, "- Adds the login form\n- Wires the session", got)
}

// The last block wins, so an earlier summary of the same task never shadows the one that closes it.
func TestExtractSummaryTakesTheLastBlock(t *testing.T) {
	t.Parallel()
	text := "<task_summary>\n- first\n</task_summary>\nmore work\n<task_summary>\n- second\n</task_summary>"

	got, ok := models.ExtractSummary(text)

	assert.True(t, ok)
	assert.Equal(t, "- second", got)
}

// An empty last block does not count: the block before it is used.
func TestExtractSummarySkipsAnEmptyLastBlock(t *testing.T) {
	t.Parallel()
	text := "<task_summary>\n- kept\n</task_summary>\n<task_summary>  \n</task_summary>"

	got, ok := models.ExtractSummary(text)

	assert.True(t, ok)
	assert.Equal(t, "- kept", got)
}

func TestExtractSummaryWithoutAWellFormedBlockFindsNothing(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"no tags at all":             "Done, all tests pass.",
		"only an empty block":        "<task_summary> </task_summary>",
		"unclosed opening tag":       "<task_summary>\n- a bullet with no end",
		"closing tag before open":    "</task_summary> then <task_summary> - a",
		"only a closing tag":         "- a bullet </task_summary>",
		"empty text":                 "",
		"tags with a different case": "<TASK_SUMMARY>\n- a\n</TASK_SUMMARY>",
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := models.ExtractSummary(text)

			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}
}

// An unclosed block after a well-formed one does not hide the well-formed one.
func TestExtractSummaryIgnoresAnUnclosedBlockAfterAWellFormedOne(t *testing.T) {
	t.Parallel()
	text := "<task_summary>\n- closed\n</task_summary>\n<task_summary>\n- never closed"

	got, ok := models.ExtractSummary(text)

	assert.True(t, ok)
	assert.Equal(t, "- closed", got)
}

func TestPromptInstructionAsksForTheBlockInTheLanguageOfTheRequest(t *testing.T) {
	t.Parallel()
	assert.True(t, strings.Contains(models.PromptInstruction, models.SummaryOpenTag))
	assert.True(t, strings.Contains(models.PromptInstruction, models.SummaryCloseTag))
	assert.Contains(t, models.PromptInstruction, "3 to 6")
	assert.Contains(t, models.PromptInstruction, `"- "`)
	assert.Contains(t, models.PromptInstruction, "language of the request")
	assert.Contains(t, models.PromptInstruction, "Write nothing after the closing tag")
}
