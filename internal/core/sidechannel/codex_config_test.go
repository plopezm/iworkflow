package sidechannel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testExe = "/opt/iwf bin/iworkflow"

// readConfig returns the config.toml of home.
func readConfig(t *testing.T, home string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, codexConfigFile))
	require.NoError(t, err)
	return string(raw)
}

// A fresh CODEX_HOME gets the block alone: one hook per event, each running the binary with its event name and no task data.
func TestInstallWritesTheBlockIntoAnEmptyHome(t *testing.T) {
	home := t.TempDir()

	changed, err := InstallCodexHooks(home, testExe)

	require.NoError(t, err)
	assert.True(t, changed)
	config := readConfig(t, home)
	assert.True(t, strings.HasPrefix(config, codexBeginMarker+"\n"))
	assert.True(t, strings.HasSuffix(config, codexEndMarker+"\n"))
	for _, event := range CodexHookEvents() {
		assert.Contains(t, config, "[[hooks."+event+"]]\n[[hooks."+event+".hooks]]\ntype = \"command\"\ncommand = \"'/opt/iwf bin/iworkflow' side-channel codex --event "+event+"\"\n")
	}
	assert.NotContains(t, config, "IWF_SIDE_CHANNEL", "the events file travels in the environment, never in the hashed command")
}

// The user's own settings and hooks stay byte for byte: the block is appended after them, and removing it restores them.
func TestInstallKeepsTheUsersConfigAndRemovingItRestoresIt(t *testing.T) {
	home := t.TempDir()
	original := "# my settings\nmodel = \"gpt-x\"\n\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"echo mine\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(original), 0o640))

	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(readConfig(t, home), original+"\n"+codexBeginMarker))

	changed, err := RemoveCodexHooks(home)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, original, readConfig(t, home))
	info, err := os.Stat(filepath.Join(home, codexConfigFile))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm(), "the mode of the user's file is kept")
}

// Removing the block of a home that had no config removes the file, so nothing is left behind.
func TestRemoveOfAHomeThatHadNoConfigLeavesNoFile(t *testing.T) {
	home := t.TempDir()
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)

	_, err = RemoveCodexHooks(home)

	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(home, codexConfigFile))
}

// A second install writes nothing: the block is already the one it would write.
func TestInstallIsIdempotent(t *testing.T) {
	home := t.TempDir()
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	before := readConfig(t, home)

	changed, err := InstallCodexHooks(home, testExe)

	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, before, readConfig(t, home))
}

// When the binary moves, the block is replaced in place: the user's part is untouched and there is one block only.
func TestInstallReplacesTheBlockWhenTheBinaryMoves(t *testing.T) {
	home := t.TempDir()
	original := "model = \"gpt-x\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(original), 0o600))
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)

	changed, err := InstallCodexHooks(home, "/usr/local/bin/iworkflow")

	require.NoError(t, err)
	assert.True(t, changed)
	config := readConfig(t, home)
	assert.Equal(t, 1, strings.Count(config, codexBeginMarker))
	assert.Contains(t, config, "command = \"'/usr/local/bin/iworkflow' side-channel codex --event Stop\"")
	assert.True(t, strings.HasPrefix(config, original+"\n"+codexBeginMarker))
}

// A user's hooks table in a form the block would conflict with is refused, and the file is left as it was.
func TestInstallRefusesAConflictingHooksDefinition(t *testing.T) {
	cases := map[string]string{
		"inline":       "hooks = { Stop = [] }\n",
		"dotted":       "hooks.Stop = []\n",
		"single":       "[hooks.Stop]\nx = 1\n",
		"unmatched":    codexBeginMarker + "\n",
		"table key":    "[hooks]\nStop = []\n",
		"comment head": "[hooks.Stop] # mine\n",
		"inner spaces": "[ hooks . Stop ]\n",
		"quoted key":   "\"hooks\".Stop = []\n",
	}
	for name, body := range cases {
		home := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(body), 0o600))

		changed, err := InstallCodexHooks(home, testExe)

		assert.Error(t, err, name)
		assert.False(t, changed, name)
		assert.Equal(t, body, readConfig(t, home), name)
	}
}

// A user's table of hook state, which codex writes after the block, survives a replacement of the block.
func TestReplacementKeepsWhatFollowsTheBlock(t *testing.T) {
	home := t.TempDir()
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	state := "\n[hooks.state.\"some-key\"]\nenabled = true\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(readConfig(t, home)+state), 0o600))

	_, err = InstallCodexHooks(home, "/usr/local/bin/iworkflow")

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(readConfig(t, home), codexEndMarker+"\n"+state))
}

// The install leaves no temporary file next to the config.
func TestInstallLeavesNoTemporaryFile(t *testing.T) {
	home := t.TempDir()
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	entries, err := os.ReadDir(home)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, codexConfigFile, entries[0].Name())
}

// The codex home is CODEX_HOME when it is set, else the .codex folder of the user.
func TestCodexHomeFollowsTheEnvironment(t *testing.T) {
	assert.Equal(t, "/c", CodexHome(func(key string) string {
		return map[string]string{"CODEX_HOME": "/c", "HOME": "/h"}[key]
	}))
	assert.Equal(t, filepath.Join("/h", ".codex"), CodexHome(func(key string) string {
		return map[string]string{"HOME": "/h"}[key]
	}))
}

// The command is one shell word for the binary path, quoted so a space or a quote in it cannot split it.
func TestShellQuoteKeepsThePathOneWord(t *testing.T) {
	assert.Equal(t, "'/a b/it'\\''s'", shellQuote("/a b/it's"))
}

// A config.toml that is a symbolic link is written through: the link stays and its target gets the block.
func TestInstallWritesThroughASymbolicLink(t *testing.T) {
	home, real := t.TempDir(), t.TempDir()
	target := filepath.Join(real, "settings.toml")
	require.NoError(t, os.WriteFile(target, []byte("model = \"gpt-x\"\n"), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(home, codexConfigFile)))

	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	info, err := os.Lstat(filepath.Join(home, codexConfigFile))
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link is kept")
	raw, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Contains(t, string(raw), codexBeginMarker)

	_, err = RemoveCodexHooks(home)
	require.NoError(t, err)
	raw, err = os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "model = \"gpt-x\"\n", string(raw))
}

// The reviewer's case: a quoted hooks header is the table hooks, so the appended Stop group would make the config invalid.
// Nothing is written.
func TestInstallRefusesAQuotedHooksHeaderThatTheBlockWouldBreak(t *testing.T) {
	home := t.TempDir()
	body := "[\"hooks\"]\nStop = []\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(body), 0o600))

	changed, err := InstallCodexHooks(home, testExe)

	assert.ErrorIs(t, err, ErrCodexConfigConflict)
	assert.False(t, changed)
	assert.Equal(t, body, readConfig(t, home))
}

// Multi-line arrays and strings outside the hooks are the user's: the block joins them, and removing it restores them byte
// for byte. A multi-line string that looks like a hooks table is text, not a table.
func TestInstallAcceptsMultiLineValuesOutsideHooks(t *testing.T) {
	home := t.TempDir()
	original := "model_instructions = \"\"\"\nKeep [hooks.Stop] as text.\nhooks = { Stop = [] }\n\"\"\"\nargs = [\n  \"a\",\n  \"b\",\n]\n\n[profiles.x]\nnote = '''\n[[hooks.Stop]]\n'''\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(original), 0o600))

	changed, err := InstallCodexHooks(home, testExe)

	require.NoError(t, err)
	assert.True(t, changed)
	assert.True(t, strings.HasPrefix(readConfig(t, home), original+"\n"+codexBeginMarker))

	_, err = RemoveCodexHooks(home)
	require.NoError(t, err)
	assert.Equal(t, original, readConfig(t, home))
}

// A config that does not parse is not written to: the block would only add to what codex cannot read.
func TestInstallRefusesAConfigThatDoesNotParse(t *testing.T) {
	home := t.TempDir()
	body := "model = \n"
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(body), 0o600))

	changed, err := InstallCodexHooks(home, testExe)

	assert.Error(t, err)
	assert.False(t, changed)
	assert.Equal(t, body, readConfig(t, home))
}

// The check of a write refuses one that changes a value of the user, even when the result still parses; the hook groups alone
// may differ.
func TestCheckCodexWriteRefusesAChangedUserValue(t *testing.T) {
	group := "[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"'/x' side-channel codex --event Stop\"\n"

	assert.NoError(t, checkCodexWrite("model = \"a\"\n", "model = \"a\"\n"+group, 1))
	assert.ErrorIs(t, checkCodexWrite("model = \"a\"\n", "model = \"b\"\n"+group, 1), ErrCodexConfigConflict)
	assert.ErrorIs(t, checkCodexWrite("model = \"a\"\n", "model = \"a\"\n"+group+group, 1), ErrCodexConfigConflict)
}

// Content codex writes between the markers (its own hook state, say) is kept when the block is replaced and when it is removed.
func TestReplacementAndRemovalKeepCodexContentInsideTheBlock(t *testing.T) {
	home := t.TempDir()
	_, err := InstallCodexHooks(home, testExe)
	require.NoError(t, err)
	state := "[hooks.state.\"some-key\"]\nenabled = true\n"
	config := readConfig(t, home)
	withState := strings.Replace(config, codexEndMarker+"\n", state+codexEndMarker+"\n", 1)
	require.NotEqual(t, config, withState)
	require.NoError(t, os.WriteFile(filepath.Join(home, codexConfigFile), []byte(withState), 0o600))

	_, err = InstallCodexHooks(home, "/usr/local/bin/iworkflow")

	require.NoError(t, err)
	replaced := readConfig(t, home)
	assert.Equal(t, 1, strings.Count(replaced, codexBeginMarker))
	assert.Contains(t, replaced, state)
	assert.Contains(t, replaced, "command = \"'/usr/local/bin/iworkflow' side-channel codex --event Stop\"")

	_, err = RemoveCodexHooks(home)
	require.NoError(t, err)
	assert.Equal(t, state, readConfig(t, home))
}
