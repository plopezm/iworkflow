package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// fakeGrants returns fixed granted workspaces, or fails.
type fakeGrants struct {
	granted []models.GrantedWorkspace
	fail    error
}

func (f *fakeGrants) Granted(context.Context, string) ([]models.GrantedWorkspace, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	return f.granted, nil
}

// runWithGrants builds the run use case of env with the grants source.
func runWithGrants(t *testing.T, env runEnv, grants application.WorkspaceGrants) runEnv {
	t.Helper()
	env.run = application.NewRunBot(application.RunDeps{
		Bots: env.repo, Chat: &scriptedChatModels{chat: env.chat}, Tools: allTools{}, Memory: env.mem, Workspaces: grants,
	})
	return env
}

// TestRunBotTellsTheBotWhichWorkspacesItSeesAndHowTheyAreMounted: the system prompt lists each granted workspace with its mode
// and its path, and the in-sandbox mount point of each, in the same order the sandbox mounts them.
func TestRunBotTellsTheBotWhichWorkspacesItSeesAndHowTheyAreMounted(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolFS}})
	env = runWithGrants(t, env, &fakeGrants{granted: []models.GrantedWorkspace{
		{WorkspaceID: "ws-a", Name: "Alpha", Path: "/home/u/alpha", Write: false},
		{WorkspaceID: "ws-b", Name: "Beta", Path: "/home/u/beta", Write: true},
	}})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	system := env.chat.requests[0].Messages[0].Content
	assert.Contains(t, system, "You are helpful.")
	assert.Contains(t, system, "Alpha at /home/u/alpha: read only. In a sandboxed shell it is /workspaces/1, read-only.")
	assert.Contains(t, system, "Beta at /home/u/beta: read and write. In a sandboxed shell it is /workspaces/2, writable.")
	assert.Contains(t, system, "Secret files", "the prompt says what the file tools ask before reading")
}

func TestRunBotDoesNotListWorkspacesWithoutAFileOrShellToolset(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolNotify}})
	env = runWithGrants(t, env, &fakeGrants{granted: []models.GrantedWorkspace{{WorkspaceID: "ws-a", Name: "Alpha", Path: "/home/u/alpha"}}})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	assert.NotContains(t, env.chat.requests[0].Messages[0].Content, "/home/u/alpha", "a bot that cannot reach files is not told about them")
}

func TestRunBotWithoutGrantsHasNoWorkspaceBlock(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolFS}})
	env = runWithGrants(t, env, &fakeGrants{})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	assert.False(t, strings.Contains(env.chat.requests[0].Messages[0].Content, "/workspaces/"))
}

// TestRunBotGoesOnWhenTheWorkspacesCannotBeRead: the run answers without the list and says so in its warnings.
func TestRunBotGoesOnWhenTheWorkspacesCannotBeRead(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolFS}})
	env = runWithGrants(t, env, &fakeGrants{fail: errors.New("catalog down")})
	env.chat.steps = []chatStep{answer("ok")}

	res, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	assert.Equal(t, "ok", res.Text)
	assert.Contains(t, strings.Join(res.Warnings, "\n"), "workspaces not listed")
	assert.Contains(t, env.chat.requests[0].Messages[0].Content, "You are helpful.")
}
