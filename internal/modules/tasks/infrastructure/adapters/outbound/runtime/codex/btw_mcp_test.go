//go:build unix

package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The fork of a btw question must not start the MCP servers of the user's codex config. These tests run the fork through a
// program that records its arguments, so they check the `-c` overrides that disable each server, not codex's own start.

// isolateCodexConfig points HOME at a fresh folder with no CODEX_HOME, and returns that home.
func isolateCodexConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	return home
}

// writeCodexConfig writes a config.toml in dir, creating dir.
func writeCodexConfig(t *testing.T, dir string, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600))
}

// recordingFork is a fork program that writes its arguments, one per line, to a log and ends without an answer.
func recordingFork(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "argv.log")
	program := filepath.Join(dir, "fork")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + env.ShellQuote(logPath) + "\n"
	require.NoError(t, os.WriteFile(program, []byte(script), 0o700))
	return program, logPath
}

// forkArgv returns the arguments the recording fork received, or nil when it was never started.
func forkArgv(t *testing.T, logPath string) []string {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// baseForkArgs are the arguments of the fork without any override: the subcommand and the disabled features.
func baseForkArgs() []string {
	args := []string{appServerSubcommand}
	for _, feature := range btwDisabledFeatures {
		args = append(args, "--disable="+feature)
	}
	return args
}

// disabledOverride is the `-c` value that disables the given server names, in the order they are written.
func disabledOverride(names ...string) string {
	entries := make([]string, 0, len(names))
	for _, name := range names {
		entries = append(entries, name+"={enabled=false}")
	}
	return "mcp_servers={" + strings.Join(entries, ",") + "}"
}

// askRecording asks one btw question through the recording fork and returns the arguments the fork received.
func askRecording(t *testing.T, adapter *BtwRuntimeAdapter, logPath string, cwd string) (*btwSink, []string) {
	t.Helper()
	sink := &btwSink{}
	require.NoError(t, adapter.Ask(context.Background(), newTaskID(t), cwd, "thr-recorded", questionOf(t, "hola"), sink.add))
	return sink, forkArgv(t, logPath)
}

// Each server of the user's config is disabled for the fork, with the entry of one server per `-c` flag: codex keeps only the
// last of several flags for the same key, so the names share one table. A disabled server is still listed, so it is covered too.
func TestBtwDisablesEveryMCPServerOfTheCodexConfig(t *testing.T) {
	home := isolateCodexConfig(t)
	writeCodexConfig(t, filepath.Join(home, ".codex"), `
[mcp_servers.alpha]
command = "/bin/true"

[mcp_servers."q\"b\\s"]
command = "/bin/true"

[mcp_servers."we.ird name"]
command = "/bin/true"

[mcp_servers.beta]
command = "/bin/true"
enabled = false
`)
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	sink, argv := askRecording(t, adapter, logPath, t.TempDir())

	want := append([]string{"-c", disabledOverride(`"alpha"`, `"beta"`, `"q\"b\\s"`, `"we.ird name"`)}, baseForkArgs()...)
	assert.Equal(t, want, argv)
	assert.Equal(t, models.NewBtwFailed("el fork terminó sin respuesta"), sink.last())
}

// The fork loads the servers of its codex home, and of each trusted project folder from the project root down to the worktree.
func TestBtwDisablesTheServersOfEveryConfigTheForkLoads(t *testing.T) {
	home := isolateCodexConfig(t)
	parent := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(parent, ".git"), 0o700))
	cwd := filepath.Join(parent, "worktree")
	writeCodexConfig(t, filepath.Join(home, ".codex"), "[mcp_servers.fromhome]\ncommand = \"/bin/true\"\n[projects.\""+parent+"\"]\ntrust_level = \"trusted\"\n")
	writeCodexConfig(t, filepath.Join(parent, ".codex"), "[mcp_servers.fromparent]\ncommand = \"/bin/true\"\n")
	writeCodexConfig(t, filepath.Join(cwd, ".codex"), "[mcp_servers.fromcwd]\ncommand = \"/bin/true\"\n")
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	_, argv := askRecording(t, adapter, logPath, cwd)

	require.NotEmpty(t, argv)
	assert.Equal(t, disabledOverride(`"fromcwd"`, `"fromhome"`, `"fromparent"`), argv[1])
}

// Configs the fork does not load add no server: the CODEX_HOME of the host, and a project folder that is not trusted.
func TestBtwIgnoresConfigsTheForkDoesNotLoad(t *testing.T) {
	isolateCodexConfig(t)
	hostHome := t.TempDir()
	t.Setenv("CODEX_HOME", hostHome)
	writeCodexConfig(t, hostHome, "[mcp_servers.hostonly]\ncommand = \"/bin/true\"\n")
	cwd := t.TempDir()
	writeCodexConfig(t, filepath.Join(cwd, ".codex"), "[mcp_servers.untrusted]\ncommand = \"/bin/true\"\n")
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	_, argv := askRecording(t, adapter, logPath, cwd)

	assert.Equal(t, baseForkArgs(), argv)
}

// A regular file named .codex is no project config: the question runs as if the folder had none.
func TestBtwTreatsAFileNamedCodexAsNoProjectConfig(t *testing.T) {
	isolateCodexConfig(t)
	cwd := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cwd, ".codex"), []byte("x"), 0o600))
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	_, argv := askRecording(t, adapter, logPath, cwd)

	assert.Equal(t, baseForkArgs(), argv)
}

// Trust follows codex: a trusted project root trusts the folders below it, an entry of a folder that says untrusted stops
// that, and an entry of a folder alone trusts only that folder.
func TestBtwProjectTrustFollowsCodex(t *testing.T) {
	cases := []struct {
		name  string
		trust map[string]string
		want  []string
	}{
		{"root trusted", map[string]string{"": "trusted"}, []string{`"fromroot"`, `"fromsub"`}},
		{"sub untrusted", map[string]string{"": "trusted", "sub": "untrusted"}, []string{`"fromroot"`}},
		{"only sub", map[string]string{"sub": "trusted"}, []string{`"fromsub"`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := isolateCodexConfig(t)
			parent := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(parent, ".git"), 0o700))
			user := ""
			for rel, level := range tc.trust {
				user += "[projects.\"" + filepath.Join(parent, rel) + "\"]\ntrust_level = \"" + level + "\"\n"
			}
			writeCodexConfig(t, filepath.Join(home, ".codex"), user)
			writeCodexConfig(t, filepath.Join(parent, ".codex"), "[mcp_servers.fromroot]\ncommand = \"/bin/true\"\n")
			sub := filepath.Join(parent, "sub")
			writeCodexConfig(t, filepath.Join(sub, ".codex"), "[mcp_servers.fromsub]\ncommand = \"/bin/true\"\n")
			program, logPath := recordingFork(t)
			adapter := newBtwRuntimeAdapter(program, "")

			_, argv := askRecording(t, adapter, logPath, sub)

			require.NotEmpty(t, argv)
			assert.Equal(t, disabledOverride(tc.want...), argv[1])
		})
	}
}

// The system config of codex is read too, from the path the adapter was built with.
func TestBtwDisablesTheServersOfTheSystemCodexConfig(t *testing.T) {
	isolateCodexConfig(t)
	system := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(system, []byte("[mcp_servers.fromsystem]\ncommand = \"/bin/true\"\n"), 0o600))
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, system)

	_, argv := askRecording(t, adapter, logPath, t.TempDir())

	require.NotEmpty(t, argv)
	assert.Equal(t, disabledOverride(`"fromsystem"`), argv[1])
}

// A config with no MCP server adds no override: the fork runs with the arguments it always had.
func TestBtwWithoutAnyMCPServerAddsNoOverride(t *testing.T) {
	isolateCodexConfig(t)
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	_, argv := askRecording(t, adapter, logPath, t.TempDir())

	assert.Equal(t, baseForkArgs(), argv)
}

// A config that does not parse is refused: the fork is not started, so no server of it can run, and the answer says why.
func TestBtwRefusesAConfigThatDoesNotParse(t *testing.T) {
	home := isolateCodexConfig(t)
	writeCodexConfig(t, filepath.Join(home, ".codex"), "[mcp_servers.alpha\ncommand = \n")
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	err := adapter.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-recorded", questionOf(t, "hola"), (&btwSink{}).add)

	require.Error(t, err)
	assert.Contains(t, err.Error(), filepath.Join(home, ".codex", "config.toml"))
	assert.Nil(t, forkArgv(t, logPath), "the fork was not started")
}

// A config whose mcp_servers is not a table cannot tell which servers it defines: the question is refused.
func TestBtwRefusesAMCPServersThatIsNotATable(t *testing.T) {
	home := isolateCodexConfig(t)
	writeCodexConfig(t, filepath.Join(home, ".codex"), "mcp_servers = \"all\"\n")
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	err := adapter.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-recorded", questionOf(t, "hola"), (&btwSink{}).add)

	require.Error(t, err)
	assert.Nil(t, forkArgv(t, logPath), "the fork was not started")
}

// A config that exists but cannot be read is refused, not skipped.
func TestBtwRefusesAConfigThatCannotBeRead(t *testing.T) {
	home := isolateCodexConfig(t)
	// A folder where the file should be: reading it fails, and the file is not missing.
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".codex", "config.toml"), 0o700))
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	err := adapter.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-recorded", questionOf(t, "hola"), (&btwSink{}).add)

	require.Error(t, err)
	assert.Nil(t, forkArgv(t, logPath), "the fork was not started")
}

// A server name that cannot be written in the override is refused: running the fork without disabling it would start it.
func TestBtwRefusesAServerNameThatCannotBeWritten(t *testing.T) {
	home := isolateCodexConfig(t)
	writeCodexConfig(t, filepath.Join(home, ".codex"), "[mcp_servers.\"line\\nbreak\"]\ncommand = \"/bin/true\"\n")
	program, logPath := recordingFork(t)
	adapter := newBtwRuntimeAdapter(program, "")

	err := adapter.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-recorded", questionOf(t, "hola"), (&btwSink{}).add)

	require.Error(t, err)
	var domain werrors.Error
	assert.ErrorAs(t, err, &domain)
	assert.Nil(t, forkArgv(t, logPath), "the fork was not started")
}

// Every name the override writes is read back, unchanged, by a TOML parser: quotes, backslashes, dots, spaces, non-ASCII and
// empty names included.
func TestBtwMCPOverrideRoundTripsEveryServerName(t *testing.T) {
	names := []string{"plain", `q"uote`, `back\slash`, "we.ird name", "ñ 名", "", "a=b", "[x]", "#hash", "tab\\t"}

	args, err := btwMCPOverrideArgs(names)

	require.NoError(t, err)
	require.Len(t, args, 2)
	assert.Equal(t, "-c", args[0])
	doc := map[string]any{}
	require.NoError(t, toml.Unmarshal([]byte(args[1]), &doc))
	servers, ok := doc["mcp_servers"].(map[string]any)
	require.True(t, ok)
	got := make([]string, 0, len(servers))
	for name, entry := range servers {
		assert.Equal(t, map[string]any{"enabled": false}, entry)
		got = append(got, name)
	}
	assert.ElementsMatch(t, names, got)
}

// A control character cannot be written in the override, so btwMCPOverrideArgs refuses it.
func TestBtwMCPOverrideRefusesControlCharacters(t *testing.T) {
	for _, name := range []string{"a\tb", "a\nb", "a\x00b", "a\x7fb"} {
		_, err := btwMCPOverrideArgs([]string{name})
		assert.Error(t, err, "name %q", name)
	}
}

// Without names there is no override at all.
func TestBtwMCPOverrideIsEmptyWithoutNames(t *testing.T) {
	args, err := btwMCPOverrideArgs(nil)

	require.NoError(t, err)
	assert.Empty(t, args)
}
