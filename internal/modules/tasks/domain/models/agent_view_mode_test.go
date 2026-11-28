package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

func TestParseAgentViewModeAcceptsTheKnownModes(t *testing.T) {
	t.Parallel()
	cases := map[string]models.AgentViewMode{
		"chat":     models.AgentViewModeChat,
		"terminal": models.AgentViewModeTerminal,
		"TERMINAL": models.AgentViewModeTerminal,
	}
	for raw, want := range cases {
		mode, ok := models.ParseAgentViewMode(raw)
		assert.True(t, ok, "%q should parse", raw)
		assert.Equal(t, want, mode, "%q", raw)
	}
}

func TestParseAgentViewModeBlankIsChat(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "   "} {
		mode, ok := models.ParseAgentViewMode(raw)
		assert.True(t, ok, "blank %q should parse", raw)
		assert.Equal(t, models.AgentViewModeChat, mode)
	}
}

func TestParseAgentViewModeRejectsUnknownValues(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"tmux", "chat2", "terminal;"} {
		_, ok := models.ParseAgentViewMode(raw)
		assert.False(t, ok, "%q should be rejected", raw)
	}
}

func TestValidatedKeepsAnUnsetViewModeUnset(t *testing.T) {
	t.Parallel()
	validated, err := models.NewTask{WorkspaceID: "ws-1", Title: "t", Prompt: "haz algo"}.Validated()
	require.NoError(t, err)
	assert.Equal(t, models.AgentViewMode(""), validated.ViewMode, "unset means: take the user's default")
}

func TestValidatedNormalizesAGivenViewMode(t *testing.T) {
	t.Parallel()
	validated, err := models.NewTask{WorkspaceID: "ws-1", Title: "t", Prompt: "haz algo", ViewMode: "TERMINAL"}.Validated()
	require.NoError(t, err)
	assert.Equal(t, models.AgentViewModeTerminal, validated.ViewMode)
}

func TestValidatedRejectsAnUnknownViewMode(t *testing.T) {
	t.Parallel()
	_, err := models.NewTask{WorkspaceID: "ws-1", Title: "t", Prompt: "haz algo", ViewMode: "tmux"}.Validated()
	require.ErrorIs(t, err, werrors.InvalidViewMode("tmux"))
}
