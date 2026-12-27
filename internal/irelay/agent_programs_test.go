package irelay

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// shimProgram writes an executable script that prints out and returns its absolute path: an agent program the operator
// installed outside the PATH of the node.
func shimProgram(t *testing.T, out string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent-shim")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nprintf '"+out+"'\n"), 0o700))
	return path
}

// startAgentNode starts a git node whose operator gave the agent programs the overrides bins.
func startAgentNode(t *testing.T, bins map[string]string) gitNode {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	root := realDir(t)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	url, _ := startNodeWithLogger(t, node, master.Fingerprint, roots, DefaultLimits(), NewEventHub(discardLogger()), discardLogger(), WithAgentBins(bins))
	return gitNode{url: url, root: root, client: relayproto.NewClient(master, node.Fingerprint)}
}

// The node answers which known agent programs it can run: one that resolves on its PATH or through an operator override is
// available, and nothing else is.
func TestAgentProgramsReportWhatTheNodeCanRun(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	node := startAgentNode(t, map[string]string{"claude": shimProgram(t, "claude")})

	result, err := relayproto.AgentPrograms(t.Context(), node.client, node.url)

	require.NoError(t, err)
	assert.Equal(t, []relayproto.AgentProgram{
		{Name: "claude", Available: true},
		{Name: "pi", Available: false},
		{Name: "gentle-shell", Available: false},
		{Name: "codex", Available: false},
	}, result.Programs)
}

// An override that names a file which is not there is not a program the node can run.
func TestAgentProgramsReportAMissingOverrideAsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	missing := filepath.Join(t.TempDir(), "gone")
	node := startAgentNode(t, map[string]string{"claude": missing})

	result, err := relayproto.AgentPrograms(t.Context(), node.client, node.url)

	require.NoError(t, err)
	assert.False(t, result.Programs[0].Available)
}

// The capability route follows the protocol version rule of every route: a peer of another version is refused.
func TestAgentProgramsRouteRequiresTheProtocolVersion(t *testing.T) {
	handler, err := NewHandler(newIdentity(t, "node-1"), testRoots(t), DefaultLimits(), NewEventHub(discardLogger()), discardLogger())
	require.NoError(t, err)

	for _, version := range []string{"", "1", "99"} {
		req := httptest.NewRequest(http.MethodGet, relayproto.AgentProgramsPath, nil)
		req.Header.Set("Relay-Protocol-Version", version)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUpgradeRequired, rec.Code, "version %q", version)
	}
	req := httptest.NewRequest(http.MethodGet, relayproto.AgentProgramsPath, nil)
	req.Header.Set("Relay-Protocol-Version", strconv.Itoa(relayproto.ProtocolVersion))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// A launch names its program; the override runs in place of the PATH lookup, so an agent installed outside the PATH runs.
func TestTerminalRunsTheOverrideOfAProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	node := startAgentNode(t, map[string]string{"claude": shimProgram(t, "override-ran")})
	require.NoError(t, os.MkdirAll(node.worktree("ws/term"), 0o750))

	status, body, _ := openRawTerminal(t, node, openFrame(t, relayproto.TerminalOpen{Path: "ws/term", Name: "claude", Rows: 24, Cols: 80}))

	require.Equal(t, http.StatusOK, status)
	output, _, _ := readFrames(body)
	assert.Contains(t, output, "override-ran")
}

// A program with no override and no PATH entry is still refused as not installed: the override names one program only.
func TestTerminalStillRefusesAProgramWithoutAnOverride(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	node := startAgentNode(t, map[string]string{"claude": shimProgram(t, "claude")})
	require.NoError(t, os.MkdirAll(node.worktree("ws/term"), 0o750))

	status, _, _ := openRawTerminal(t, node, openFrame(t, relayproto.TerminalOpen{Path: "ws/term", Name: "pi", Rows: 24, Cols: 80}))

	assert.Equal(t, http.StatusUnprocessableEntity, status)
}

// The overrides are checked when the node is configured: a name that is empty or has a separator, or a path that is not
// absolute, is refused before the node serves.
func TestNewProgramsRefusesABadOverride(t *testing.T) {
	abs := shimProgram(t, "x")
	cases := map[string]map[string]string{
		"empty name":    {"": abs},
		"name with sep": {"a/b": abs},
		"relative path": {"claude": "bin/claude"},
		"empty path":    {"claude": ""},
	}
	for name, bins := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewPrograms(bins)
			require.Error(t, err)
		})
	}
	_, err := NewPrograms(map[string]string{"claude": abs})
	require.NoError(t, err)
}
