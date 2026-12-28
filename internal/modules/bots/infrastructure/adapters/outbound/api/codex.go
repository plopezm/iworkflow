package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// codexBinary is looked up on the PATH when the config names no binary, as claude is.
const codexBinary = "codex"

var (
	// ErrCodexNotInstalled means no codex CLI is on the PATH (or the configured binary is missing).
	ErrCodexNotInstalled = errors.New("codex CLI not found: install the Codex CLI, then run `codex login` in a terminal")
	// ErrCodexNotSignedIn means the CLI has no login. Its own output is never returned: it could carry anything.
	ErrCodexNotSignedIn = errors.New("codex CLI is not signed in: run `codex login` in a terminal, then try again")
)

// CodexConfig sets how the codex CLI is found and run. The zero value is the default: `codex` from the PATH, the same limits as
// the claude-code kind (five minutes per call, two calls at a time, 8 MiB of output).
type CodexConfig struct {
	// Binary is the name or path of the CLI. Empty means "codex".
	Binary string
	// LookPath resolves Binary. Nil means exec.LookPath; tests inject their own.
	LookPath func(file string) (string, error)
	// Timeout ends a call and kills its processes. Zero means DefaultClaudeCodeTimeout.
	Timeout time.Duration
	// MaxConcurrent caps the calls that run at once. Zero means DefaultClaudeCodeConcurrency.
	MaxConcurrent int
	// MaxOutputBytes caps the answer of one call. Zero means DefaultClaudeCodeMaxOutput.
	MaxOutputBytes int
}

// codexRunner runs the CLI. Its slots channel is the concurrency cap, shared by every chat model of one ChatModels.
type codexRunner struct {
	binary   string
	lookPath func(string) (string, error)
	timeout  time.Duration
	maxOut   int
	slots    chan struct{}
}

func newCodexRunner(cfg CodexConfig) *codexRunner {
	runner := &codexRunner{binary: cfg.Binary, lookPath: cfg.LookPath, timeout: cfg.Timeout, maxOut: cfg.MaxOutputBytes}
	if runner.binary == "" {
		runner.binary = codexBinary
	}
	if runner.lookPath == nil {
		runner.lookPath = exec.LookPath
	}
	if runner.timeout <= 0 {
		runner.timeout = DefaultClaudeCodeTimeout
	}
	if runner.maxOut <= 0 {
		runner.maxOut = DefaultClaudeCodeMaxOutput
	}
	slots := cfg.MaxConcurrent
	if slots <= 0 {
		slots = DefaultClaudeCodeConcurrency
	}
	runner.slots = make(chan struct{}, slots)
	return runner
}

// CodexChat answers through the Codex CLI installed on this machine, run non-interactively with the login the user already
// has. It never reads or sends a token: the CLI does that with its own login. Its tools are off (see codexArgv), so tool calls
// are emulated in the prompt as they are for claude-code (see claudePrompt and toolCallsFrom). The CLI takes no system prompt
// argument: the bot's system prompt is sent first, in the prompt. The CLI reports no token usage in this mode, so the usage is
// zero. MaxOutputTokens is not honoured: the CLI has no flag for it.
type CodexChat struct {
	runner *codexRunner
	model  string
}

// Complete runs one call. The effort must be a known level; it is checked before any process starts.
func (c *CodexChat) Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error) {
	if err := validateEffort(request.Effort); err != nil {
		return models.ChatResponse{}, err
	}
	system, prompt, err := claudePrompt(request.Messages, request.Tools)
	if err != nil {
		return models.ChatResponse{}, err
	}
	input := prompt
	if system != "" {
		input = system + "\n\n" + prompt
	}
	text, err := c.runner.run(ctx, c.model, string(request.Effort), input)
	if err != nil {
		return models.ChatResponse{}, err
	}
	response := models.ChatResponse{Stop: models.StopEnd}
	if calls := toolCallsFrom(text, request.Tools, newToolCallID); len(calls) > 0 {
		if len(calls) > maxEmulatedToolCalls {
			return models.ChatResponse{}, fmt.Errorf("%w: the codex CLI asked for %d tool calls, more than the %d allowed in one reply", berrors.ErrProviderResponse, len(calls), maxEmulatedToolCalls)
		}
		response.ToolCalls = calls
		response.Stop = models.StopToolUse
		return response, nil
	}
	if strings.TrimSpace(text) == "" {
		return models.ChatResponse{}, fmt.Errorf("%w: the codex CLI answered with an empty result", berrors.ErrProviderResponse)
	}
	response.Text = text
	return response, nil
}

// run executes one exec call in an empty folder, with a clean environment, and returns the answer the CLI wrote to its
// output file. The folder and the file live in a temporary folder of the call, removed when it ends.
func (r *codexRunner) run(ctx context.Context, model string, effort string, prompt string) (string, error) {
	binary, err := r.lookPath(r.binary)
	if err != nil {
		return "", fmt.Errorf("%w: %w", berrors.ErrProviderRequest, ErrCodexNotInstalled)
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return "", fmt.Errorf("%w: waiting for a codex CLI slot: %w", berrors.ErrProviderRequest, ctx.Err())
	}

	scratch, err := os.MkdirTemp("", "iworkflow-codex-")
	if err != nil {
		return "", fmt.Errorf("%w: create the working folder of the codex CLI: %w", berrors.ErrProviderRequest, err)
	}
	// Best effort: the folders are ours and hold nothing the caller needs once the call ends.
	defer func() { _ = os.RemoveAll(scratch) }()
	work := filepath.Join(scratch, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		return "", fmt.Errorf("%w: create the working folder of the codex CLI: %w", berrors.ErrProviderRequest, err)
	}
	answerFile := filepath.Join(scratch, "answer.txt")

	args := codexArgv(codexArgs{Dir: work, OutFile: answerFile, Model: model, Effort: effort})
	out := runCLI(ctx, cliCall{binary: binary, args: args, env: codexEnv(os.Environ()), dir: work, prompt: prompt, timeout: r.timeout, maxOut: r.maxOut})
	if out.startErr != nil {
		return "", fmt.Errorf("%w: start the codex CLI: %w", berrors.ErrProviderRequest, out.startErr)
	}
	if out.runErr != nil {
		if out.ctxErr == nil && out.timedOut {
			return "", fmt.Errorf("%w: the codex CLI did not answer within %s", berrors.ErrProviderRequest, r.timeout)
		}
		if out.ctxErr != nil {
			return "", fmt.Errorf("%w: %w", berrors.ErrProviderRequest, out.ctxErr)
		}
		var exitErr *exec.ExitError
		if errors.As(out.runErr, &exitErr) {
			return "", classifyCodexFailure(out.stderr.String(), exitErr.ExitCode())
		}
		return "", fmt.Errorf("%w: start the codex CLI: %w", berrors.ErrProviderRequest, out.runErr)
	}
	if out.ioErr != nil {
		return "", fmt.Errorf("%w: read the codex CLI output: %w", berrors.ErrProviderRequest, out.ioErr)
	}
	// The stdout of exec is not the answer: the answer is the file. A truncated stdout therefore changes nothing.
	return readCodexAnswer(answerFile, r.maxOut)
}

// readCodexAnswer reads the last message the CLI wrote. A file that was never written is an empty answer, which the caller
// reports; a file over the limit is refused rather than read whole.
func readCodexAnswer(path string, limit int) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: read the codex CLI answer: %w", berrors.ErrProviderResponse, err)
	}
	if info.Size() > int64(limit) {
		return "", fmt.Errorf("%w: the codex CLI answer exceeds %d bytes", berrors.ErrProviderResponse, limit)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%w: read the codex CLI answer: %w", berrors.ErrProviderResponse, err)
	}
	// The line break the CLI ends its message with is not part of the answer.
	return strings.TrimRight(string(data), "\r\n"), nil
}

// classifyCodexFailure maps a failed call to a user-facing error from its stderr. Only a line that starts with the CLI's own
// "Not logged in" is a missing login: the conversation the CLI echoes on stderr can carry the same words in the middle of a line.
// A known reason (rate limit, quota, unknown model, rejected flag) is named with its status; anything else is the status alone.
// The message is always a fixed text: neither the CLI's line nor the prompt it may repeat is ever returned.
func classifyCodexFailure(stderr string, exitCode int) error {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Not logged in") {
			return fmt.Errorf("%w: %w", berrors.ErrProviderRequest, ErrCodexNotSignedIn)
		}
	}
	if reason := codexFailureReason(stderr); reason != "" {
		return fmt.Errorf("%w: the codex CLI refused the call: %s (exit status %d)", berrors.ErrProviderRequest, reason, exitCode)
	}
	return fmt.Errorf("%w: the codex CLI exited with status %d", berrors.ErrProviderRequest, exitCode)
}

// codexFailureReason says why the CLI refused a call, read from its own error lines only: a line that starts with "error:"
// ("ERROR:" or clap's "error:"), the colon included. The conversation the CLI echoes is never a reason. It returns one fixed
// text, or "" when no error line names a known reason. A bare "unrecognized" is not a flag: an unknown model is reported that way.
func codexFailureReason(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		if !strings.HasPrefix(lower, "error:") {
			continue
		}
		switch {
		case anyOf(lower, "unexpected argument", "unrecognized option", "unrecognized argument", "unknown option", "unknown argument"):
			return "the CLI rejected a flag, which may mean its version does not match"
		case anyOf(lower, "rate limit", "too many requests"):
			return "rate limit reached, try again later"
		case anyOf(lower, "quota", "usage limit", "billing"):
			return "quota or usage limit reached"
		case strings.Contains(lower, "model") && anyOf(lower, "not found", "does not exist", "unknown model", "not supported", "not available", "do not have access"):
			return "the model is unknown or not available"
		}
	}
	return ""
}

// anyOf reports whether s holds one of the words.
func anyOf(s string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}

// parseCodexStatus reads the stderr of `codex login status`. "Logged in using ChatGPT" is the one subscription session. An API key
// login ("API key configured - ...") and every other login are readable and not connected, so the screen does not claim a
// subscription session for them. ok is false when no status line is there, so the status is unreadable.
func parseCodexStatus(out []byte) (loggedIn bool, ok bool) {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Logged in using ChatGPT"):
			return true, true
		case strings.HasPrefix(line, "Logged in using "), strings.HasPrefix(line, "API key configured"), strings.HasPrefix(line, "Not logged in"):
			return false, true
		}
	}
	return false, false
}
