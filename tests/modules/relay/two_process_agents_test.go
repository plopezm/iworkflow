package relay_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// shimTemplate is an agent program the node runs in these tests, in place of a real agent. It prints its name, its
// arguments and the side-channel environment the node gave it, and appends one line to the events file the node named. The
// test reads what the node did, and no real agent has to be installed.
const shimTemplate = `#!/bin/sh
echo "shim-NAME args=$*"
echo "events=$IWF_SIDE_CHANNEL"
echo "host=$GENTLE_SHELL_INTERACTIVE_HOST"
if [ -n "$IWF_SIDE_CHANNEL" ]; then echo '{"shim":"NAME"}' >> "$IWF_SIDE_CHANNEL"; fi
`

// shimAgents writes one shim per name into a scratch folder and returns the folder. The node's PATH is this folder alone, so
// the node finds exactly these programs and nothing installed on the test machine.
func shimAgents(t *testing.T, names ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the agent shims are POSIX shell scripts")
	}
	dir := realDir(t, t.TempDir())
	for _, name := range names {
		script := strings.ReplaceAll(shimTemplate, "NAME", name)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700)) //nolint:gosec // a test script the node runs
	}
	return dir
}

// startAgentNode runs one node whose PATH is path, over a fresh root, and returns the node and that root.
func startAgentNode(t *testing.T, bin string, m *master, path string) (*nodeProcess, string) {
	t.Helper()
	root := realDir(t, t.TempDir())
	node := startNode(t, bin, nodeOptions{
		Listen:            "127.0.0.1:0",
		DataDir:           realDir(t, t.TempDir()),
		Root:              root,
		MasterFingerprint: m.identity.Fingerprint,
		Home:              realDir(t, t.TempDir()),
		Path:              path,
	})
	return node, root
}

// Two node processes answer which agents they run from their own PATH: "ana" has the three agent programs of relay mode and
// "luis" has Claude Code only. The master asks each one over the pinned channel and gets exactly what its PATH holds.
func TestTwoProcessNodesAnswerTheAgentsTheirPathHolds(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	ana, _ := startAgentNode(t, bin, m, shimAgents(t, "claude", "pi", "gentle-shell"))
	luis, _ := startAgentNode(t, bin, m, shimAgents(t, "claude"))
	m.registerNode("node-ana", "ana", ana)
	m.registerNode("node-luis", "luis", luis)
	ctx := contextWithin(t, 30*time.Second)

	anaSet, err := m.remote.Programs(ctx, "node-ana")
	require.NoError(t, err)
	assert.True(t, anaSet.Known, "a node that answers the capability route is known")
	for _, name := range []string{"claude", "pi", "gentle-shell"} {
		assert.True(t, anaSet.Has(name), "ana runs %s from its PATH", name)
	}

	luisSet, err := m.remote.Programs(ctx, "node-luis")
	require.NoError(t, err)
	assert.True(t, luisSet.Known)
	assert.True(t, luisSet.Has("claude"), "luis runs claude from its PATH")
	assert.False(t, luisSet.Has("pi"), "luis has no pi on its PATH, so the master must not offer it there")
	assert.False(t, luisSet.Has("gentle-shell"), "luis has no gentle-shell on its PATH")
}

// A Claude, a pi and a gentle-shell launch run their shims on the node, in the task folder. The node sets the side channel of
// pi and gentle-shell itself: the events file is under its own root, and the shim's line lands there. The master sent a program
// name and a hook name only.
func TestTwoProcessAgentLaunchesRunTheShimsOnTheNode(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	node, root := startAgentNode(t, bin, m, shimAgents(t, "claude", "pi", "gentle-shell"))
	m.registerNode(nodeID, "ana", node)
	require.NoError(t, os.MkdirAll(nodeFolderOf(root), 0o750))
	ctx := contextWithin(t, 90*time.Second)
	client := relayproto.NewClient(m.identity, node.Fingerprint)

	claude := runAgentLaunch(t, ctx, client, node, relayproto.TerminalOpen{
		Name: "claude", Path: taskWorktree, Hook: relayproto.TerminalHookClaude, Rows: 24, Cols: 80,
	})
	assert.Contains(t, claude, "shim-claude args=--settings ", "claude gets its settings file on the command line")
	assert.Contains(t, claude, root, "the settings file lives under the node root, never a path the master named")

	for _, name := range []string{"pi", "gentle-shell"} {
		out := runAgentLaunch(t, ctx, client, node, relayproto.TerminalOpen{
			Name: name, Path: taskWorktree, Hook: relayproto.TerminalHookPi, Rows: 24, Cols: 80,
		})
		assert.Contains(t, out, "shim-"+name+" args=-e ", "%s loads the pi extension first", name)
		assert.Contains(t, out, "host=1", "%s gets the gentle-shell host flag from the node", name)
		events := lineValue(t, out, "events=")
		assert.True(t, strings.HasPrefix(events, root+string(filepath.Separator)), "the events file is under the node root: %s", events)
		written, err := os.ReadFile(events)
		require.NoError(t, err)
		assert.Contains(t, string(written), `{"shim":"`+name+`"}`, "the shim's line reached the events file the node named")
	}
}

// A node without the program refuses the launch with program_not_found and starts nothing: the program is named in the
// refusal, and no process of the launch is left on the node.
func TestTwoProcessNodeRefusesALaunchOfAProgramItDoesNotHave(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	node, root := startAgentNode(t, bin, m, shimAgents(t, "claude"))
	require.NoError(t, os.MkdirAll(nodeFolderOf(root), 0o750))
	ctx := contextWithin(t, 30*time.Second)
	client := relayproto.NewClient(m.identity, node.Fingerprint)

	_, err := relayproto.OpenTerminal(ctx, client, "https://"+node.Address, relayproto.TerminalOpen{
		Name: "pi", Path: taskWorktree, Hook: relayproto.TerminalHookPi, Rows: 24, Cols: 80,
	})

	var refused *relayproto.RemoteError
	require.ErrorAs(t, err, &refused, "the refusal is an answer of the node")
	assert.Equal(t, http.StatusUnprocessableEntity, refused.Status)
	assert.Equal(t, relayproto.CodeProgramNotFound, refused.Code)
	assert.Contains(t, refused.Message, "pi", "the refusal names the program")
}

// runAgentLaunch opens the launch on the node, reads its output to the end and returns it. The launch must exit with code 0.
func runAgentLaunch(t *testing.T, ctx context.Context, client *http.Client, node *nodeProcess, open relayproto.TerminalOpen) string {
	t.Helper()
	terminal, err := relayproto.OpenTerminal(ctx, client, "https://"+node.Address, open)
	require.NoError(t, err)
	out := string(readAllWithin(t, terminal, 60*time.Second))
	code, exited := terminal.ExitCode()
	require.True(t, exited, "the program of %s ended", open.Name)
	assert.Equal(t, 0, code, "the shim of %s exits with 0; output: %s", open.Name, out)
	require.NoError(t, terminal.Close())
	return out
}

// lineValue returns the rest of the first line of out that starts with prefix, and fails when there is none.
func lineValue(t *testing.T, out string, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			return rest
		}
	}
	require.Failf(t, "no line starts with "+prefix, "output: %s", out)
	return ""
}
