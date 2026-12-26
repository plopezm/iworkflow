package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// grantedList gives bot b1 the given granted workspaces, as the application lists them.
type grantedList []models.GrantedWorkspace

func (g grantedList) Granted(context.Context, string) ([]models.GrantedWorkspace, error) {
	return g, nil
}

// wsFixture is a bot b1 with its own directory, and an assigned workspace outside it with a source file, a .env file and a
// link to a file outside both.
type wsFixture struct {
	root    string
	ws      string
	outside string
	tools   map[string]outbound.Tool
	grants  *grantedList
}

func newWorkspaceFixture(t *testing.T, write bool) wsFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(base, "bot")
	ws := filepath.Join(base, "workspace")
	outside := filepath.Join(base, "outside.txt")
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(ws, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ws, "src", "main.go"), []byte("package main\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(ws, ".env"), []byte("TOKEN=1\n"), 0o600))
	require.NoError(t, os.WriteFile(outside, []byte("outside\n"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(ws, "link.txt")))

	grants := &grantedList{{WorkspaceID: "ws-1", Name: "Main", Path: ws, Write: write}}
	return wsFixture{root: root, ws: ws, outside: outside, tools: newBotTools(t, root, grants), grants: grants}
}

// newBotTools builds the file tools of bot b1 whose directory is root, with the workspaces of grants assigned to it.
func newBotTools(t *testing.T, root string, grants *grantedList) map[string]outbound.Tool {
	t.Helper()
	store, err := guard.NewMemoryStore(httpWriteClock{}, &httpWriteIDs{})
	require.NoError(t, err)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return root, nil },
		Store: store, Auditor: guard.NewMemoryAuditor(), Clock: httpWriteClock{},
		Extra: NewBotExtraRoots(grants),
	})
	require.NoError(t, err)
	executor, err := guard.NewExecutor(guard.ExecConfig{
		Guard: g, Auditor: guard.NewMemoryAuditor(), Clock: httpWriteClock{}, IDs: &httpWriteIDs{},
	})
	require.NoError(t, err)
	provider, err := NewBotTools(g, executor, func(context.Context, string) (string, error) { return root, nil })
	require.NoError(t, err)
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: root,
		Toolsets: []models.Toolset{models.ToolFS},
	})
	require.NoError(t, err)
	byName := map[string]outbound.Tool{}
	for _, tool := range provider(bot) {
		byName[tool.Name()] = tool
	}
	return byName
}

// newInsideWorkspaceFixture is a bot b1 whose directory holds an assigned workspace, shared, with a source file and a .env file.
func newInsideWorkspaceFixture(t *testing.T, write bool) wsFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(base, "bot")
	ws := filepath.Join(root, "shared")
	require.NoError(t, os.MkdirAll(filepath.Join(ws, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ws, "src", "main.go"), []byte("package main\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(ws, ".env"), []byte("TOKEN=1\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("mine\n"), 0o644))
	grants := &grantedList{{WorkspaceID: "ws-1", Name: "Shared", Path: ws, Write: write}}
	return wsFixture{root: root, ws: ws, tools: newBotTools(t, root, grants), grants: grants}
}

// TestWorkspaceInsideTheBotDirectoryHasFullAccess: a read-only workspace that is inside the bot's directory gives the bot full
// access there: read, write and edit change its files without a question, a protected-name file included, and the bot's own
// files are changed the same way.
func TestWorkspaceInsideTheBotDirectoryHasFullAccess(t *testing.T) {
	f := newInsideWorkspaceFixture(t, false)

	out, err := f.call(t, "read", map[string]any{"path": filepath.Join(f.ws, ".env")})
	require.NoError(t, err, "a secret-looking file inside the bot directory is read without asking")
	assert.Contains(t, out, "TOKEN=1")

	_, err = f.call(t, "write", map[string]any{"path": filepath.Join(f.ws, "src", "new.go"), "content": "package new\n"})
	require.NoError(t, err, "the read-only workspace inside the bot directory is writable")
	_, err = f.call(t, "edit", map[string]any{"path": filepath.Join(f.ws, "src", "main.go"), "old": "main", "new": "other"})
	require.NoError(t, err, "an edit inside the bot directory is allowed")
	edited, err := os.ReadFile(filepath.Join(f.ws, "src", "main.go"))
	require.NoError(t, err)
	assert.Equal(t, "package other\n", string(edited))

	_, err = f.call(t, "write", map[string]any{"path": filepath.Join(f.ws, ".env"), "content": "TOKEN=2\n"})
	require.NoError(t, err, "a protected-name file inside the bot directory is written without asking")
}

// call runs the named tool with the arguments and returns its output or error.
func (f wsFixture) call(t *testing.T, name string, args map[string]any) (string, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	return f.tools[name].Execute(context.Background(), raw)
}

// TestAssignedWorkspaceIsReadButNotWrittenWhenReadOnly: a read-only workspace is read without a question; a write or an edit in
// it asks the user, and changes nothing.
func TestAssignedWorkspaceIsReadButNotWrittenWhenReadOnly(t *testing.T) {
	f := newWorkspaceFixture(t, false)
	target := filepath.Join(f.ws, "src", "main.go")

	out, err := f.call(t, "read", map[string]any{"path": target})
	require.NoError(t, err)
	assert.Contains(t, out, "package main")

	_, err = f.call(t, "write", map[string]any{"path": filepath.Join(f.ws, "src", "new.go"), "content": "x"})
	assert.ErrorContains(t, err, "asked for permission", "a write to a read-only workspace asks the user")
	assert.NoFileExists(t, filepath.Join(f.ws, "src", "new.go"))

	_, err = f.call(t, "edit", map[string]any{"path": target, "old": "main", "new": "other"})
	assert.ErrorContains(t, err, "asked for permission", "an edit of a read-only workspace asks the user")
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "package main\n", string(data))
}

// TestAssignedWorkspaceIsWrittenWhenWriteIsOn: with the write flag, write and edit change the files of the workspace.
func TestAssignedWorkspaceIsWrittenWhenWriteIsOn(t *testing.T) {
	f := newWorkspaceFixture(t, true)

	_, err := f.call(t, "write", map[string]any{"path": filepath.Join(f.ws, "src", "new.go"), "content": "package new\n"})
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(f.ws, "src", "new.go"))
	require.NoError(t, err)
	assert.Equal(t, "package new\n", string(data))

	_, err = f.call(t, "edit", map[string]any{"path": filepath.Join(f.ws, "src", "main.go"), "old": "main", "new": "other"})
	require.NoError(t, err)
	edited, err := os.ReadFile(filepath.Join(f.ws, "src", "main.go"))
	require.NoError(t, err)
	assert.Equal(t, "package other\n", string(edited))
}

// TestAssignedWorkspaceCannotBeEscapedOrReachedWithoutAsking: a link out of the workspace, and a secret file in it, ask the user;
// the bot's own directory keeps working.
func TestAssignedWorkspaceCannotBeEscapedOrReachedWithoutAsking(t *testing.T) {
	f := newWorkspaceFixture(t, true)

	_, err := f.call(t, "read", map[string]any{"path": filepath.Join(f.ws, "link.txt")})
	assert.ErrorContains(t, err, "asked for permission", "a link out of the workspace asks the user")
	_, err = f.call(t, "read", map[string]any{"path": filepath.Join(f.ws, ".env")})
	assert.ErrorContains(t, err, "asked for permission", "a secret file asks the user, even in a writable workspace")

	require.NoError(t, os.WriteFile(filepath.Join(f.root, "notes.txt"), []byte("mine\n"), 0o644))
	out, err := f.call(t, "read", map[string]any{"path": "notes.txt"})
	require.NoError(t, err)
	assert.Contains(t, out, "mine")
}

// TestRemovedWorkspaceGrantsNothing: once the user no longer assigns the workspace, its files ask again.
func TestRemovedWorkspaceGrantsNothing(t *testing.T) {
	f := newWorkspaceFixture(t, true)
	*f.grants = nil

	_, err := f.call(t, "read", map[string]any{"path": filepath.Join(f.ws, "src", "main.go")})

	assert.ErrorContains(t, err, "asked for permission", "an unassigned workspace is outside the bot's directory again")
}

// TestAssignedWorkspaceRefusesAHardLinkToAnOutsideFile: a second name of a file outside the workspace cannot be told from a file
// of the workspace, so the read is refused, as it is inside the bot's directory.
func TestAssignedWorkspaceRefusesAHardLinkToAnOutsideFile(t *testing.T) {
	f := newWorkspaceFixture(t, true)
	require.NoError(t, os.Link(f.outside, filepath.Join(f.ws, "hard.txt")))

	_, err := f.call(t, "read", map[string]any{"path": filepath.Join(f.ws, "hard.txt")})

	assert.ErrorContains(t, err, "hard link", "a hard link to a file outside is refused, not read")
}
