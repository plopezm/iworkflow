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

// TestRunBotTellsTheBotWhichWorkspacesItSeesAndTheTools: the system prompt lists each granted workspace with its mode and its
// real path, and says that only the file tools reach them. It names no sandbox mount point. The shell claim is qualified: a
// sandboxed command does not reach them, and without an OS sandbox an approved command is not confined.
func TestRunBotTellsTheBotWhichWorkspacesItSeesAndTheTools(t *testing.T) {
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
	assert.Contains(t, system, "Alpha at /home/u/alpha: read only.")
	assert.Contains(t, system, "Beta at /home/u/beta: read and write.")
	assert.Contains(t, system, "Outside your directory only the file tools (read, write, edit) reach them, at these real paths: sandboxed shell commands never do; "+
		"without an OS sandbox, a shell command the user approves is not confined and can reach them.")
	assert.NotContains(t, system, "/workspaces/", "no sandbox mount point is named")
	assert.Contains(t, system, "Your directory has full access, files and shell, whatever a workspace in it says.")
	assert.Contains(t, system, "Secret files", "the prompt says what the file tools ask before reading")
}

// TestRunBotGivesFullAccessToAWorkspaceInsideTheBotDirectory: a workspace that is the bot's directory or lies inside it is not
// announced as read-only, and not as unreachable by shell: the prompt says it has full access, files and shell.
func TestRunBotGivesFullAccessToAWorkspaceInsideTheBotDirectory(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolFS}})
	env = runWithGrants(t, env, &fakeGrants{granted: []models.GrantedWorkspace{
		{WorkspaceID: "ws-a", Name: "Shared", Path: "/home/u/bot/shared", Write: false, Inside: true},
	}})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	system := env.chat.requests[0].Messages[0].Content
	assert.Contains(t, system, "Shared at /home/u/bot/shared: full access, files and shell, because it is your directory or lies inside it.")
	assert.NotContains(t, system, "Shared at /home/u/bot/shared: read only", "a workspace inside the bot directory is not announced as read-only")
}

// TestRunBotDoesNotListWorkspacesWithoutTheFileToolset: only the file tools reach a workspace, so a bot without them is not told
// about it, even when it has the shell.
func TestRunBotDoesNotListWorkspacesWithoutTheFileToolset(t *testing.T) {
	for name, toolsets := range map[string][]models.Toolset{
		"notify only": {models.ToolNotify},
		"shell only":  {models.ToolBash},
	} {
		env := newRunEnv(t, application.RunOptions{}, allTools{})
		addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: toolsets})
		env = runWithGrants(t, env, &fakeGrants{granted: []models.GrantedWorkspace{{WorkspaceID: "ws-a", Name: "Alpha", Path: "/home/u/alpha"}}})
		env.chat.steps = []chatStep{answer("ok")}

		_, err := runOnce(t, env, "hi")

		require.NoError(t, err, name)
		assert.NotContains(t, env.chat.requests[0].Messages[0].Content, "/home/u/alpha", "%s: a bot without the file tools is not told about the workspace", name)
	}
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
