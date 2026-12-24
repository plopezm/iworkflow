package application_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// externalProbe is an integrations tool: it reads external content only for the calls its reads predicate accepts.
type externalProbe struct {
	*probeTool
	reads func(args json.RawMessage) bool
}

func (p *externalProbe) ReadsExternal(args json.RawMessage) bool { return p.reads(args) }

func integrationsProbe(reads func(args json.RawMessage) bool) *externalProbe {
	return &externalProbe{probeTool: &probeTool{name: "integrations", toolset: models.ToolIntegrations}, reads: reads}
}

const integrationRead = `{"action":"run","integration":"fake","operation":"list_issues","arguments":{"repo":"owner/repo"}}`
const integrationWrite = `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"t"}}`

func readsOnlyListIssues(args json.RawMessage) bool {
	var in struct {
		Operation string `json:"operation"`
	}
	return json.Unmarshal(args, &in) == nil && in.Operation == "list_issues"
}

// runsReadExternal is the rule of the integrations tool (its ReadsExternal): every run marks the conversation, a write included.
func runsReadExternal(args json.RawMessage) bool {
	var in struct {
		Action string `json:"action"`
	}
	return json.Unmarshal(args, &in) == nil && in.Action == "run"
}

// An integration read marks the conversation the same way a web read does, so http_request is gated after it.
func TestRunBotMarksTheConversationAfterAnIntegrationRead(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{integrationsProbe(readsOnlyListIssues)})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolIntegrations}})
	env.chat.steps = []chatStep{askTool("c1", "integrations", integrationRead), answer("done")}

	result, err := runOnce(t, env, "list the issues")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "a read of external content marks the conversation")
}

// Every run of the integrations tool marks the conversation, a write included: the answer of a write comes from outside too, so
// the conversation is treated as having read external content (the tool reports this per call, see ReadsExternal).
func TestRunBotMarksTheConversationAfterAnIntegrationWrite(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{integrationsProbe(runsReadExternal)})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolIntegrations}})
	env.chat.steps = []chatStep{askTool("c1", "integrations", integrationWrite), answer("done")}

	result, err := runOnce(t, env, "open an issue")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "a write's answer comes from outside, so it marks the conversation")
}

// A failed read is marked too: the content may have arrived before the failure (fail closed, as for web reads).
func TestRunBotMarksAFailedIntegrationRead(t *testing.T) {
	failing := integrationsProbe(readsOnlyListIssues)
	failing.err = errors.New("connection reset after the request was sent")
	env := newRunEnv(t, application.RunOptions{}, allTools{failing})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolIntegrations}})
	env.chat.steps = []chatStep{askTool("c1", "integrations", integrationRead), answer("it failed")}

	result, err := runOnce(t, env, "list the issues")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID))
}
