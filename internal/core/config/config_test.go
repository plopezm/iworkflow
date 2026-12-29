package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/config"
	"iworkflow/internal/core/datahome"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestDefaultsLiveUnderTheDataFolderInHome(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u"}))

	require.NoError(t, err)
	require.Equal(t, "/home/u/.iworkflow/workspaces.db", cfg.DatabaseURL)
	require.Equal(t, "/home/u/.iworkflow/worktrees", cfg.WorktreesDir)
	require.Equal(t, "/home/u/.iworkflow/agents-files", cfg.AgentsFilesDir)
	require.Equal(t, "/home/u/.iworkflow/attachments", cfg.AttachmentsDir)
	require.Equal(t, "/home/u/.iworkflow/side-channel", cfg.SideChannelDir)
	require.Equal(t, "/home/u/.iworkflow/cursor-sessions", cfg.CursorSessionsDir)
	require.Equal(t, "/home/u/.iworkflow/agy-sessions", cfg.AgySessionsDir)
	require.Equal(t, "/home/u/.iworkflow/codex-threads", cfg.CodexThreadsDir)
	require.Equal(t, "/home/u/.pi/gentle-ai", cfg.GentlePiConfigHome)
	require.Equal(t, "gentle-shell", cfg.GentleShellBin)
	require.Equal(t, "pi", cfg.PiBin)
	require.Equal(t, "claude", cfg.ClaudeBin)
	require.Equal(t, "agent", cfg.CursorBin)
	require.Equal(t, "agy", cfg.AgyBin)
	require.Equal(t, "codex", cfg.CodexBin)
	require.Equal(t, "/home/u", cfg.HomeDir)
	require.Equal(t, "/home/u/.claude/.credentials.json", cfg.ClaudeCredentialsPath)
	require.Equal(t, "", cfg.ClaudeUsageURL)
	require.Equal(t, "/home/u/.codex/sessions", cfg.CodexSessionsDir)
}

func TestUsageSourcesCanBeOverriddenFromTheEnvironment(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{
		"HOME":                   "/home/u",
		"IWF_CLAUDE_CREDENTIALS": "/x/creds.json",
		"IWF_CLAUDE_USAGE_URL":   " http://127.0.0.1:9/usage ",
		"IWF_CODEX_SESSIONS_DIR": "/x/codex",
	}))

	require.NoError(t, err)
	require.Equal(t, "/x/creds.json", cfg.ClaudeCredentialsPath)
	require.Equal(t, "http://127.0.0.1:9/usage", cfg.ClaudeUsageURL)
	require.Equal(t, "/x/codex", cfg.CodexSessionsDir)
}

func TestUserProfileIsUsedWhenHomeIsMissingOrEmpty(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "", "USERPROFILE": "C:/Users/u"}))

	require.NoError(t, err)
	require.Equal(t, "C:/Users/u", cfg.HomeDir)
}

func TestMissingHomeIsAnError(t *testing.T) {
	_, err := config.FromEnv(env(nil))

	require.ErrorIs(t, err, config.ErrMissingHome)
}

func TestEnvironmentValuesWinOverDefaults(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{
		"HOME":           "/home/u",
		"IWF_CLAUDE_BIN": "/bin/claude",
	}))

	require.NoError(t, err)
	require.Equal(t, "/bin/claude", cfg.ClaudeBin)
}

func TestBlankValuesFallBackToDefaults(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_CLAUDE_BIN": " "}))

	require.NoError(t, err)
	require.Equal(t, "claude", cfg.ClaudeBin)
}

func TestIWFHomeMovesEveryDataPath(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_HOME": "/srv/iwf"}))

	require.NoError(t, err)
	require.Equal(t, "/srv/iwf", cfg.DataDir)
	require.Equal(t, "/srv/iwf/workspaces.db", cfg.DatabaseURL)
	require.Equal(t, "/srv/iwf/worktrees", cfg.WorktreesDir)
	require.Equal(t, "/srv/iwf/agents-files", cfg.AgentsFilesDir)
	require.Equal(t, "/srv/iwf/attachments", cfg.AttachmentsDir)
	require.Equal(t, "/srv/iwf/cursor-sessions", cfg.CursorSessionsDir)
	require.Equal(t, "/srv/iwf/agy-sessions", cfg.AgySessionsDir)
	require.Equal(t, "/srv/iwf/models/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25", cfg.ASRModelDir)
	require.Equal(t, "/home/u", cfg.HomeDir)
}

func TestDefaultDataDirIsDotIworkflowInHome(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u"}))

	require.NoError(t, err)
	require.Equal(t, "/home/u/.iworkflow", cfg.DataDir)
}

func TestBlankIWFHomeFallsBackToTheDefault(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_HOME": "  "}))

	require.NoError(t, err)
	require.Equal(t, "/home/u/.iworkflow", cfg.DataDir)
}

func TestIWFHomeWorksWithoutHome(t *testing.T) {
	dir, err := config.DataDir(env(map[string]string{"IWF_HOME": "/srv/iwf"}))

	require.NoError(t, err)
	require.Equal(t, "/srv/iwf", dir)
}

func TestTheRetiredPathVariablesAreIgnored(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{
		"HOME":                    "/home/u",
		"IWF_DATABASE_URL":        "/x/app.db",
		"IWF_WORKTREES_DIR":       "/wt",
		"IWF_ATTACHMENTS_DIR":     "/att",
		"IWF_AGENTS_FILES_DIR":    "/af",
		"IWF_CURSOR_SESSIONS_DIR": "/cs",
		"IWF_ASR_MODEL_DIR":       "/m",
	}))

	require.NoError(t, err)
	require.Equal(t, "/home/u/.iworkflow/workspaces.db", cfg.DatabaseURL)
	require.Equal(t, "/home/u/.iworkflow/worktrees", cfg.WorktreesDir)
	require.Equal(t, "/home/u/.iworkflow/attachments", cfg.AttachmentsDir)
	require.Equal(t, "/home/u/.iworkflow/agents-files", cfg.AgentsFilesDir)
	require.Equal(t, "/home/u/.iworkflow/cursor-sessions", cfg.CursorSessionsDir)
	require.Equal(t, "/home/u/.iworkflow/models/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25", cfg.ASRModelDir)
}

// pointerEnv is an environment whose per-user configuration folder is a temporary one, with the pointer
// file already written to point at target (when target is not empty).
func pointerEnv(t *testing.T, target string, extra map[string]string) func(string) string {
	t.Helper()
	root := t.TempDir()
	values := map[string]string{"HOME": root, "USERPROFILE": root, "XDG_CONFIG_HOME": filepath.Join(root, "cfg"), "APPDATA": filepath.Join(root, "cfg")}
	for name, value := range extra {
		values[name] = value
	}
	getenv := env(values)
	if target != "" {
		pointer, err := datahome.PointerPath(runtime.GOOS, getenv)
		require.NoError(t, err)
		require.NoError(t, datahome.Write(pointer, target))
	}
	return getenv
}

func TestThePointerMovesEveryDataPath(t *testing.T) {
	target := filepath.Join(t.TempDir(), "moved")
	require.NoError(t, os.MkdirAll(target, 0o755))

	cfg, err := config.FromEnv(pointerEnv(t, target, nil))

	require.NoError(t, err)
	require.Equal(t, target, cfg.DataDir)
	require.Equal(t, filepath.Join(target, "workspaces.db"), cfg.DatabaseURL)
	require.Equal(t, filepath.Join(target, "worktrees"), cfg.WorktreesDir)
}

func TestIWFHomeBeatsThePointer(t *testing.T) {
	target := filepath.Join(t.TempDir(), "moved")
	custom := filepath.Join(t.TempDir(), "custom")

	dir, err := config.DataDir(pointerEnv(t, target, map[string]string{"IWF_HOME": custom}))

	require.NoError(t, err)
	require.Equal(t, custom, dir)
}

func TestWithoutPointerOrIWFHomeTheDefaultStays(t *testing.T) {
	getenv := pointerEnv(t, "", nil)

	dir, err := config.DataDir(getenv)

	require.NoError(t, err)
	require.Equal(t, filepath.Join(getenv("HOME"), ".iworkflow"), dir)
}

func TestACorruptPointerStopsTheStartInsteadOfFallingBack(t *testing.T) {
	getenv := pointerEnv(t, "", nil)
	pointer, err := datahome.PointerPath(runtime.GOOS, getenv)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(pointer), 0o755))
	require.NoError(t, os.WriteFile(pointer, []byte("relative\n"), 0o600))

	_, err = config.DataDir(getenv)

	require.ErrorIs(t, err, datahome.ErrCorruptPointer)
}

func TestAPointerToAMissingFolderStopsTheStart(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "unmounted")
	getenv := pointerEnv(t, gone, nil)

	_, err := config.DataDir(getenv)

	require.ErrorIs(t, err, datahome.ErrTargetMissing)
	require.NoDirExists(t, gone, "the check does not create the folder")
}

func TestPiBtwForksFindThePiAgentDirAndTheirExtensions(t *testing.T) {
	defaults, err := config.FromEnv(env(map[string]string{"HOME": "/home/u"}))
	require.NoError(t, err)
	require.Equal(t, "/home/u/.pi/agent", defaults.PiAgentDir)
	require.Empty(t, defaults.PiBtwExtensions, "discovery is the default: no extension is configured")

	configured, err := config.FromEnv(env(map[string]string{
		"HOME":                  "/home/u",
		"PI_CODING_AGENT_DIR":   "/opt/pi",
		"IWF_PI_BTW_EXTENSIONS": "/opt/bridge" + string(filepath.ListSeparator) + "/opt/other",
	}))
	require.NoError(t, err)
	require.Equal(t, "/opt/pi", configured.PiAgentDir)
	require.Equal(t, []string{"/opt/bridge", "/opt/other"}, configured.PiBtwExtensions)

	blank, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_PI_BTW_EXTENSIONS": "  "}))
	require.NoError(t, err)
	require.Empty(t, blank.PiBtwExtensions, "a blank list is no list")
}

// A relative extension would resolve inside the worktree, which the task agent can write: only absolute paths are
// accepted, and a list holding one that is not is an error that stops the start, as the other configuration errors do.
func TestPiBtwExtensionsRejectRelativePaths(t *testing.T) {
	for _, value := range []string{"relative/bridge", "./bridge", "~/bridge", "/opt/bridge" + string(filepath.ListSeparator) + "bridge"} {
		t.Run(value, func(t *testing.T) {
			_, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_PI_BTW_EXTENSIONS": value}))

			require.ErrorIs(t, err, config.ErrRelativePiBtwExtension)
			require.ErrorContains(t, err, "IWF_PI_BTW_EXTENSIONS")
		})
	}
}

func TestCodexBinIsReadFromTheEnvironmentOrDefaultsToThePath(t *testing.T) {
	cfg, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_CODEX_BIN": "/opt/codex/bin/codex"}))
	require.NoError(t, err)
	require.Equal(t, "/opt/codex/bin/codex", cfg.CodexBin)

	blank, err := config.FromEnv(env(map[string]string{"HOME": "/home/u", "IWF_CODEX_BIN": " "}))
	require.NoError(t, err)
	require.Equal(t, "codex", blank.CodexBin)
}

func TestFromEnvManagedSearch(t *testing.T) {
	for value, want := range map[string]bool{"": true, "on": true, "off": false, " OFF ": false} {
		values := map[string]string{"HOME": t.TempDir(), "IWF_HOME": t.TempDir(), "IWF_SEARXNG": value}
		cfg, err := config.FromEnv(env(values))
		require.NoError(t, err)
		require.Equal(t, want, cfg.ManagedSearch, "IWF_SEARXNG=%q", value)
	}
}
