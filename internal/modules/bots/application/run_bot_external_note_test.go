package application_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// noteProbe reads no external content by its own rule, but notes one while it runs, as a listing that shows an MCP server does.
type noteProbe struct{ *probeTool }

func (p *noteProbe) ReadsExternal(json.RawMessage) bool { return false }

func (p *noteProbe) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	application.NoteExternalRead(ctx)
	return p.probeTool.Execute(ctx, args)
}

// A call that notes an external read marks the conversation, even when its own rule says it reads nothing.
func TestRunBotMarksTheConversationWhenACallNotesAnExternalRead(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{&noteProbe{probeTool: &probeTool{name: "integrations", toolset: models.ToolIntegrations}}})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolIntegrations}})
	env.chat.steps = []chatStep{askTool("c1", "integrations", `{"action":"list"}`), answer("done")}

	result, err := runOnce(t, env, "list the integrations")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID))
}
