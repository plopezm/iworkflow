package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// Defaults of the Claude Code adapter.
const (
	// DefaultClaudeCodeTimeout ends a call that takes longer. The CLI and what it started are killed with it.
	DefaultClaudeCodeTimeout = 5 * time.Minute
	// DefaultClaudeCodeConcurrency is how many CLI calls run at once, so a bot cannot fork-bomb the user's subscription.
	DefaultClaudeCodeConcurrency = 2
	// DefaultClaudeCodeMaxOutput caps the stdout of one call.
	DefaultClaudeCodeMaxOutput = 8 << 20

	// claudeBinary is looked up on the PATH when the config names no binary.
	claudeBinary = "claude"
	// maxClaudeStderr caps what is kept of stderr. It is read only to tell a missing login apart and is never returned.
	maxClaudeStderr = 64 << 10
	// maxClaudeSystemBytes keeps --system-prompt below the per-argument limit of the OS (128 KiB on Linux).
	maxClaudeSystemBytes = 100 << 10
	// claudeKillGrace bounds how long the output pipes may stay open after the kill.
	claudeKillGrace = 5 * time.Second
)

var (
	// ErrClaudeCodeNotInstalled means no claude CLI is on the PATH (or the configured binary is missing).
	ErrClaudeCodeNotInstalled = errors.New("claude CLI not found: install Claude Code, then run `claude` in a terminal and sign in with /login")
	// ErrClaudeCodeNotSignedIn means the CLI has no login. Its own output is never returned: it could carry anything.
	ErrClaudeCodeNotSignedIn = errors.New("claude CLI is not signed in: run `claude` in a terminal, sign in with /login, then try again")
)

// ClaudeCodeConfig sets how the claude CLI is found and run. The zero value is the default: `claude` from the PATH, five
// minutes per call, two calls at a time and 8 MiB of output.
type ClaudeCodeConfig struct {
	// Binary is the name or path of the CLI. Empty means "claude".
	Binary string
	// LookPath resolves Binary. Nil means exec.LookPath; tests inject their own.
	LookPath func(file string) (string, error)
	// Timeout ends a call and kills its processes. Zero means DefaultClaudeCodeTimeout.
	Timeout time.Duration
	// MaxConcurrent caps the calls that run at once. Zero means DefaultClaudeCodeConcurrency.
	MaxConcurrent int
	// MaxOutputBytes caps the stdout of one call. Zero means DefaultClaudeCodeMaxOutput.
	MaxOutputBytes int
}

// claudeRunner runs the CLI. Its slots channel is the concurrency cap, shared by every chat model of one ChatModels.
type claudeRunner struct {
	binary   string
	lookPath func(string) (string, error)
	timeout  time.Duration
	maxOut   int
	slots    chan struct{}
}

func newClaudeRunner(cfg ClaudeCodeConfig) *claudeRunner {
	runner := &claudeRunner{binary: cfg.Binary, lookPath: cfg.LookPath, timeout: cfg.Timeout, maxOut: cfg.MaxOutputBytes}
	if runner.binary == "" {
		runner.binary = claudeBinary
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

// ClaudeCodeChat answers through the Claude Code CLI installed on this machine, in print mode, with the login the user
// already has. It never reads or sends a token: the CLI does that with its own login. Its tools are off, so tool calls
// are emulated in the prompt (see claudePrompt and toolCallsFrom). MaxOutputTokens is not honoured: print mode has no
// flag for it.
type ClaudeCodeChat struct {
	runner *claudeRunner
	model  string
}

// maxEmulatedToolCalls caps the tool calls one emulated reply may carry.
const maxEmulatedToolCalls int = 8

// Complete runs one call. The effort must be a known level and the system prompt must fit an argument; both are checked
// before any process starts.
func (c *ClaudeCodeChat) Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error) {
	if err := validateEffort(request.Effort); err != nil {
		return models.ChatResponse{}, err
	}
	system, prompt, err := claudePrompt(request.Messages, request.Tools)
	if err != nil {
		return models.ChatResponse{}, err
	}
	if len(system) > maxClaudeSystemBytes {
		return models.ChatResponse{}, fmt.Errorf("%w: the system prompt is %d bytes, more than the %d the claude CLI takes as an argument", berrors.ErrInvalidBot, len(system), maxClaudeSystemBytes)
	}
	result, err := c.runner.run(ctx, claudeArgv(claudeArgs{Model: c.model, Effort: string(request.Effort), System: system}), prompt)
	if err != nil {
		return models.ChatResponse{}, err
	}
	response := models.ChatResponse{
		Usage: models.Usage{InputTokens: result.Usage.InputTokens, OutputTokens: result.Usage.OutputTokens},
		Stop:  models.StopEnd,
	}
	if calls := toolCallsFrom(result.Result, request.Tools, newToolCallID); len(calls) > 0 {
		if len(calls) > maxEmulatedToolCalls {
			return models.ChatResponse{}, fmt.Errorf("%w: the claude CLI asked for %d tool calls, more than the %d allowed in one reply", berrors.ErrProviderResponse, len(calls), maxEmulatedToolCalls)
		}
		response.ToolCalls = calls
		response.Stop = models.StopToolUse
		return response, nil
	}
	if strings.TrimSpace(result.Result) == "" {
		return models.ChatResponse{}, fmt.Errorf("%w: the claude CLI answered with an empty result", berrors.ErrProviderResponse)
	}
	response.Text = result.Result
	return response, nil
}

// claudeResult is the single result object `claude -p --output-format json` prints.
type claudeResult struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// run executes one call: it takes a slot, runs the CLI in a fresh empty folder with a clean environment, feeds the prompt
// on stdin and kills the whole process tree at the timeout or when ctx is done. Errors never carry stderr or the prompt.
func (r *claudeRunner) run(ctx context.Context, args []string, prompt string) (claudeResult, error) {
	binary, err := r.lookPath(r.binary)
	if err != nil {
		return claudeResult{}, fmt.Errorf("%w: %w", berrors.ErrProviderRequest, ErrClaudeCodeNotInstalled)
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return claudeResult{}, fmt.Errorf("%w: waiting for a claude CLI slot: %w", berrors.ErrProviderRequest, ctx.Err())
	}
	runCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "iworkflow-claude-")
	if err != nil {
		return claudeResult{}, fmt.Errorf("%w: create the working folder of the claude CLI: %w", berrors.ErrProviderRequest, err)
	}
	// Best effort: the folder is ours, empty for the call, and holds nothing the caller needs once the call ends.
	defer func() { _ = os.RemoveAll(dir) }()

	stdout := newCappedBuffer(r.maxOut)
	stderr := newCappedBuffer(maxClaudeStderr)
	// The output goes to our own pipes, not to exec's copy goroutines: the write ends are handed to the CLI, and the read
	// ends let the kill find whatever still holds them open.
	outR, outW, err := os.Pipe()
	if err != nil {
		return claudeResult{}, fmt.Errorf("%w: create the stdout pipe of the claude CLI: %w", berrors.ErrProviderRequest, err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeFiles(outR, outW)
		return claudeResult{}, fmt.Errorf("%w: create the stderr pipe of the claude CLI: %w", berrors.ErrProviderRequest, err)
	}
	// The command context never cancels: the tree is killed below, while the CLI still lives, because exec would kill
	// only the CLI and its children would be lost.
	cmd := exec.CommandContext(context.WithoutCancel(runCtx), binary, args...)
	cmd.Dir = dir
	cmd.Env = claudeEnv(os.Environ())
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stdout = outW
	cmd.Stderr = errW
	cmd.WaitDelay = claudeKillGrace
	startInGroup(cmd)
	if err := cmd.Start(); err != nil {
		closeFiles(outR, outW, errR, errW)
		return claudeResult{}, fmt.Errorf("%w: start the claude CLI: %w", berrors.ErrProviderRequest, err)
	}
	// The parent keeps its write ends only until the CLI has them: readers see end of file once the CLI and anything it
	// left behind have closed them.
	closeFiles(outW, errW)
	// Recording starts at once: a process that leaves the group is only findable while its parent lives.
	tree := watchCall(ctx, cmd)

	var readers sync.WaitGroup
	var copyErrs [2]error
	readers.Add(2)
	go func() {
		defer readers.Done()
		defer closeFiles(outR)
		// The buffer never fails a write, so the copy only fails when the pipe itself does.
		_, copyErrs[0] = io.Copy(stdout, outR)
	}()
	go func() {
		defer readers.Done()
		defer closeFiles(errR)
		_, copyErrs[1] = io.Copy(stderr, errR)
	}()

	// cmd.Wait only reaps the CLI: the pipes are plain files, so no copy goroutine holds Wait back (stdin is a reader
	// whose write ends at the pipe buffer or at WaitDelay). The goroutine is owned here and its result is always received.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var runErr, killErr error
	select {
	case runErr = <-waitCh:
		// The CLI exited: whatever it left running is killed now, while the pipes may still be open.
		killErr = killCall(ctx, tree, outR, errR)
	case <-runCtx.Done():
		// The tree is killed while the CLI still lives, so its children are found through it.
		killErr = killCall(ctx, tree, outR, errR)
		runErr = <-waitCh
	}

	readersDone := make(chan struct{})
	go func() {
		readers.Wait()
		close(readersDone)
	}()
	grace := time.NewTimer(claudeKillGrace)
	select {
	case <-readersDone:
	case <-grace.C:
		// Last resort: a pipe that stays open after the kill is closed by force, so the call still returns.
		closeFiles(outR, errR)
		<-readersDone
	}
	grace.Stop()

	if runErr != nil {
		if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return claudeResult{}, fmt.Errorf("%w: the claude CLI did not answer within %s", berrors.ErrProviderRequest, r.timeout)
		}
		if ctx.Err() != nil {
			return claudeResult{}, fmt.Errorf("%w: %w", berrors.ErrProviderRequest, ctx.Err())
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return claudeResult{}, classifyFailure(stdout.String()+"\n"+stderr.String(), exitErr.ExitCode())
		}
		return claudeResult{}, fmt.Errorf("%w: start the claude CLI: %w", berrors.ErrProviderRequest, runErr)
	}
	if err := errors.Join(killErr, copyErrs[0], copyErrs[1]); err != nil {
		return claudeResult{}, fmt.Errorf("%w: read the claude CLI output: %w", berrors.ErrProviderRequest, err)
	}
	if stdout.truncated {
		return claudeResult{}, fmt.Errorf("%w: the claude CLI output exceeds %d bytes", berrors.ErrProviderResponse, r.maxOut)
	}
	result, err := decodeClaudeResult(stdout.Bytes())
	if err != nil {
		return claudeResult{}, err
	}
	if result.IsError {
		return claudeResult{}, classifyFailure(result.Result+"\n"+stderr.String(), 0)
	}
	return result, nil
}

// classifyFailure maps a failed call to a user-facing error. The text is only searched: a missing login gets the sign-in
// message, and anything else says the status, never the output.
func classifyFailure(text string, exitCode int) error {
	lower := strings.ToLower(text)
	for _, marker := range []string{"not logged in", "/login", "authentication"} {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("%w: %w", berrors.ErrProviderRequest, ErrClaudeCodeNotSignedIn)
		}
	}
	if exitCode == 0 {
		return fmt.Errorf("%w: the claude CLI reported an error", berrors.ErrProviderRequest)
	}
	return fmt.Errorf("%w: the claude CLI exited with status %d", berrors.ErrProviderRequest, exitCode)
}

// decodeClaudeResult reads the result object, or the list of messages that holds it, as the CLI may print it.
func decodeClaudeResult(raw []byte) (claudeResult, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var messages []json.RawMessage
		if err := json.Unmarshal(trimmed, &messages); err != nil {
			return claudeResult{}, fmt.Errorf("%w: the claude CLI output is not JSON", berrors.ErrProviderResponse)
		}
		for i := len(messages) - 1; i >= 0; i-- {
			var message claudeResult
			if json.Unmarshal(messages[i], &message) == nil && message.Type == "result" {
				return message, nil
			}
		}
		return claudeResult{}, fmt.Errorf("%w: the claude CLI output has no result", berrors.ErrProviderResponse)
	}
	var result claudeResult
	if err := json.Unmarshal(trimmed, &result); err != nil || result.Type != "result" {
		return claudeResult{}, fmt.Errorf("%w: the claude CLI output is not a result", berrors.ErrProviderResponse)
	}
	return result, nil
}

// closeFiles closes files the caller has finished with. A second close of the same file is harmless.
func closeFiles(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// cappedBuffer keeps at most limit bytes and records that the rest was dropped. It never fails a write, so a long output
// does not break the pipe the CLI writes to.
type cappedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func newCappedBuffer(limit int) *cappedBuffer { return &cappedBuffer{limit: limit} }

// Write keeps what fits and drops the rest.
func (b *cappedBuffer) Write(p []byte) (int, error) {
	room := b.limit - b.buf.Len()
	if len(p) > room {
		b.truncated = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

// Bytes returns what was kept.
func (b *cappedBuffer) Bytes() []byte { return b.buf.Bytes() }

// String returns what was kept.
func (b *cappedBuffer) String() string { return b.buf.String() }
