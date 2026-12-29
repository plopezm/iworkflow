// Package config reads the process configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"iworkflow/internal/core/datahome"
)

const (
	defaultGentleShellBin    = "gentle-shell"
	defaultPiBin             = "pi"
	defaultClaudeBin         = "claude"
	defaultCursorBin         = "agent"
	defaultCursorSessionsDir = "cursor-sessions"
	defaultAgyBin            = "agy"
	defaultCodexBin          = "codex"
	defaultAgySessionsDir    = "agy-sessions"
	defaultDataDir           = ".iworkflow"
	defaultDatabaseFile      = "workspaces.db"
	defaultWorktreesDir      = "worktrees"
	defaultAgentsFilesDir    = "agents-files"
	defaultAttachmentsDir    = "attachments"
	defaultSideChannelDir    = "side-channel"
	defaultModelsDir         = "models"
	defaultASRModelName      = "sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25"
	defaultGentlePiConfigDir = ".pi/gentle-ai"
	defaultClaudeCredentials = ".claude/.credentials.json"
	defaultCodexSessionsDir  = ".codex/sessions"
	defaultCodexThreadsDir   = "codex-threads"
	defaultPiAgentDir        = ".pi/agent"
)

// ErrMissingHome is returned when neither HOME nor USERPROFILE is set.
var ErrMissingHome = errors.New("missing environment variable HOME")

// ErrRelativePiBtwExtension is a relative path in IWF_PI_BTW_EXTENSIONS. It would resolve in the worktree, which the task
// agent can write, so only absolute paths are accepted.
var ErrRelativePiBtwExtension = errors.New("IWF_PI_BTW_EXTENSIONS must hold absolute paths")

// Config is the process configuration (a `.env` file is loaded by main before reading).
type Config struct {
	// DataDir is the folder every data path below hangs off (IWF_HOME, default ~/.iworkflow).
	DataDir string
	// DatabaseURL is the path to the SQLite file.
	DatabaseURL string
	// GentleShellBin is the gentle-shell executable launched in RPC mode.
	GentleShellBin string
	// PiBin is the pi executable (without gentle-ai) launched in RPC mode.
	PiBin string
	// ClaudeBin is the Claude Code executable launched in stream-json mode.
	ClaudeBin string
	// CursorBin is the Cursor agent executable, launched as `agent acp`.
	CursorBin string
	// CursorSessionsDir stores each task's Cursor session id (to resume).
	CursorSessionsDir string
	// AgyBin is the Antigravity CLI executable, launched as `agy acp`.
	AgyBin string
	// AgySessionsDir stores each task's agy session id (to resume).
	AgySessionsDir string
	// CodexBin is the Codex CLI executable (IWF_CODEX_BIN), launched in the terminal of a codex task.
	CodexBin string
	// WorktreesDir is the root folder where task worktrees are created.
	WorktreesDir string
	// HomeDir is the user's home (starting point of the directory explorer).
	HomeDir string
	// GentlePiConfigHome holds gentle-pi's configuration (`profiles.json`).
	GentlePiConfigHome string
	// AgentsFilesDir stores the uploaded AGENTS.md files.
	AgentsFilesDir string
	// AttachmentsDir stores the images attached to tasks.
	AttachmentsDir string
	// SideChannelDir holds the private per-task files the terminal agents report their lifecycle through.
	SideChannelDir string
	// ClaudeCredentialsPath is the file Claude Code keeps its OAuth login in (IWF_CLAUDE_CREDENTIALS); the usage bar
	// reads the subscription token from it.
	ClaudeCredentialsPath string
	// ClaudeUsageURL overrides the Claude usage endpoint (IWF_CLAUDE_USAGE_URL); empty keeps the real one.
	ClaudeUsageURL string
	// CodexSessionsDir is the folder of the Codex session rollouts (IWF_CODEX_SESSIONS_DIR).
	CodexSessionsDir string
	// CodexThreadsDir stores each task's codex thread id (to resume the chat).
	CodexThreadsDir string
	// ASRModelDir is the folder of the pre-converted Qwen3-ASR model that transcribes the recorded prompts.
	ASRModelDir string
	// PiAgentDir is the agent directory of pi (PI_CODING_AGENT_DIR, default ~/.pi/agent). The btw forks of pi find the
	// extension of a packaged provider in its npm folder.
	PiAgentDir string
	// PiBtwExtensions replaces the extensions the btw forks of pi load (IWF_PI_BTW_EXTENSIONS, paths separated as in PATH).
	// Empty keeps the discovery of the extension of the session's provider.
	PiBtwExtensions []string
	// ManagedSearch lets the app install and run a local SearXNG for the bots. IWF_SEARXNG=off turns it off.
	ManagedSearch bool
}

// DataDir is the folder holding everything iworkflow stores. IWF_HOME wins; else the folder the pointer
// names (written when the data folder is moved from the settings screen); else ~/.iworkflow. A corrupt
// pointer is an error: falling back would open an empty default folder and look like lost data.
func DataDir(getenv func(string) string) (string, error) {
	if custom := strings.TrimSpace(getenv("IWF_HOME")); custom != "" {
		return custom, nil
	}
	if pointer, err := datahome.PointerPath(runtime.GOOS, getenv); err == nil {
		moved, readErr := datahome.Read(pointer)
		if readErr != nil {
			return "", fmt.Errorf("data folder: %w", readErr)
		}
		if moved != "" {
			if _, statErr := os.Stat(moved); statErr != nil {
				return "", fmt.Errorf("data folder: %w: %s (remove %s to go back to the default folder)", datahome.ErrTargetMissing, moved, pointer)
			}
			return moved, nil
		}
	}
	home := firstNonEmpty(getenv("HOME"), getenv("USERPROFILE"))
	if home == "" {
		return "", ErrMissingHome
	}
	return filepath.Join(home, defaultDataDir), nil
}

// FromEnv builds the configuration from the given variable lookup (os.Getenv in production).
// Every data path is derived from the data folder; only IWF_HOME or the pointer move them.
func FromEnv(getenv func(string) string) (Config, error) {
	home := firstNonEmpty(getenv("HOME"), getenv("USERPROFILE"))
	if home == "" {
		return Config{}, ErrMissingHome
	}
	dataDir, err := DataDir(getenv)
	if err != nil {
		return Config{}, err
	}
	piBtwExtensions, err := pathList(getenv("IWF_PI_BTW_EXTENSIONS"))
	if err != nil {
		return Config{}, err
	}
	return Config{
		DataDir:            dataDir,
		ManagedSearch:      !strings.EqualFold(strings.TrimSpace(getenv("IWF_SEARXNG")), "off"),
		DatabaseURL:        filepath.Join(dataDir, defaultDatabaseFile),
		GentleShellBin:     valueOr(getenv("IWF_GENTLE_SHELL_BIN"), defaultGentleShellBin),
		PiBin:              valueOr(getenv("IWF_PI_BIN"), defaultPiBin),
		ClaudeBin:          valueOr(getenv("IWF_CLAUDE_BIN"), defaultClaudeBin),
		CursorBin:          valueOr(getenv("IWF_CURSOR_BIN"), defaultCursorBin),
		CursorSessionsDir:  filepath.Join(dataDir, defaultCursorSessionsDir),
		AgyBin:             valueOr(getenv("IWF_AGY_BIN"), defaultAgyBin),
		AgySessionsDir:     filepath.Join(dataDir, defaultAgySessionsDir),
		CodexThreadsDir:    filepath.Join(dataDir, defaultCodexThreadsDir),
		CodexBin:           valueOr(getenv("IWF_CODEX_BIN"), defaultCodexBin),
		WorktreesDir:       filepath.Join(dataDir, defaultWorktreesDir),
		HomeDir:            home,
		GentlePiConfigHome: valueOr(getenv("IWF_GENTLE_PI_CONFIG_HOME"), filepath.Join(home, defaultGentlePiConfigDir)),
		AgentsFilesDir:     filepath.Join(dataDir, defaultAgentsFilesDir),
		AttachmentsDir:     filepath.Join(dataDir, defaultAttachmentsDir),
		SideChannelDir:     filepath.Join(dataDir, defaultSideChannelDir),
		ASRModelDir:        filepath.Join(dataDir, defaultModelsDir, defaultASRModelName),

		ClaudeCredentialsPath: valueOr(getenv("IWF_CLAUDE_CREDENTIALS"), filepath.Join(home, defaultClaudeCredentials)),
		ClaudeUsageURL:        strings.TrimSpace(getenv("IWF_CLAUDE_USAGE_URL")),
		CodexSessionsDir:      valueOr(getenv("IWF_CODEX_SESSIONS_DIR"), filepath.Join(home, defaultCodexSessionsDir)),
		PiAgentDir:            valueOr(getenv("PI_CODING_AGENT_DIR"), filepath.Join(home, defaultPiAgentDir)),
		PiBtwExtensions:       piBtwExtensions,
	}, nil
}

// pathList splits a list of paths separated as in PATH, dropping the blank entries. A blank value is no list. Every path
// must be absolute: a relative one would resolve inside the worktree.
func pathList(value string) ([]string, error) {
	var paths []string
	for _, entry := range filepath.SplitList(value) {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if !filepath.IsAbs(trimmed) {
			return nil, fmt.Errorf("%w: %q", ErrRelativePiBtwExtension, trimmed)
		}
		paths = append(paths, trimmed)
	}
	return paths, nil
}

// valueOr returns value, or fallback when value is blank.
func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
