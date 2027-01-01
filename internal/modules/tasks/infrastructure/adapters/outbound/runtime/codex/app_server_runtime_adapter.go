// Package codex holds the runtime adapters of the Codex CLI: its chat, over `codex app-server`. The terminal UI is in the
// terminal package.
//
//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical across runtimes.
package codex

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime"
)

// appServerSubcommand runs codex as its JSON-RPC server over stdio: `codex app-server`.
const appServerSubcommand = "app-server"

// thinkingOff is the thinking level that sends no effort.
const thinkingOff = "off"

// AppServerRuntimeAdapter runs the chat of codex through `codex app-server`, one process per task.
//
// The thread id of each task is kept in threadsDir/<task> and reopened with thread/resume when the task resumes. An
// empty threadsDir keeps nothing, so a resume starts a new thread.
type AppServerRuntimeAdapter struct {
	process    *runtime.ProcessRuntime
	baseArgs   []string
	threadsDir string
}

var _ outbound.AgentRuntime = (*AppServerRuntimeAdapter)(nil)

// NewAppServerRuntimeAdapter builds the real runtime: `<program> app-server`.
func NewAppServerRuntimeAdapter(program string, threadsDir string) *AppServerRuntimeAdapter {
	return NewAppServerRuntimeAdapterWithCommand(program, []string{appServerSubcommand}, threadsDir)
}

// NewAppServerRuntimeAdapterWithCommand runs an arbitrary command that speaks the app-server protocol (useful in tests).
func NewAppServerRuntimeAdapterWithCommand(program string, baseArgs []string, threadsDir string) *AppServerRuntimeAdapter {
	return &AppServerRuntimeAdapter{
		process:    runtime.NewProcessRuntime(program),
		baseArgs:   baseArgs,
		threadsDir: threadsDir,
	}
}

// WithStopTimeout sets the graceful-stop budget before the process is forced.
func (a *AppServerRuntimeAdapter) WithStopTimeout(timeout time.Duration) *AppServerRuntimeAdapter {
	a.process = a.process.WithStopTimeout(timeout)
	return a
}

// capabilities declares what the codex chat supports: dialogs (command and file-change approvals), model and effort
// selection, resume, btw (a read-only fork of the thread, see BtwRuntimeAdapter) and follow-ups, queued until the turn ends.
// Steering, modes, subagents and status hooks are not declared.
func capabilities() models.AgentCapabilities {
	return models.AgentCapabilities{
		Dialogs:        true,
		FollowUp:       true,
		ModelSelection: true,
		ThinkingLevels: true,
		Resume:         true,
		Btw:            true,
	}
}

// threadFile is where the thread id of the task is saved; empty when the adapter keeps nothing.
func (a *AppServerRuntimeAdapter) threadFile(taskID models.TaskID) string {
	if a.threadsDir == "" {
		return ""
	}
	return filepath.Join(a.threadsDir, taskID.String())
}

// readThread returns the thread saved in file, when there is one and it is not blank.
func readThread(file string) (string, bool) {
	if file == "" {
		return "", false
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	trimmed := strings.TrimSpace(string(raw))
	return trimmed, trimmed != ""
}

// saveThread writes the thread id to file, creating its folder when needed. A failure is only logged: the thread keeps
// running, it just cannot be resumed.
func saveThread(file string, threadID string) {
	if file == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		slog.Warn("no se pudo guardar la sesión de codex", "file", file, "error", err)
		return
	}
	if err := os.WriteFile(file, []byte(threadID), 0o644); err != nil {
		slog.Warn("no se pudo guardar la sesión de codex", "file", file, "error", err)
	}
}

// Start launches the codex chat of the task. resume reopens the thread saved for the task, when there is one.
func (a *AppServerRuntimeAdapter) Start(ctx context.Context, taskID models.TaskID, cwd string, resume bool, options models.LaunchOptions, sink inbound.AgentEventSink) error {
	threadFile := a.threadFile(taskID)
	config := appServerConfig{cwd: cwd, addDirs: slices.Clone(options.AddDirs)}
	if resume {
		if saved, ok := readThread(threadFile); ok {
			config.resumeThread = &saved
		} else {
			config.announceNew = true
			slog.Warn("codex: no saved thread to resume; starting a new conversation", "task", taskID.String())
		}
	}
	if options.Model != nil {
		model := options.Model.Model
		config.model = &model
	}
	if options.Thinking != nil && *options.Thinking != thinkingOff {
		effort := *options.Thinking
		config.effort = &effort
	}
	protocol := newAppServerProtocol(config, func(threadID string) {
		saveThread(threadFile, threadID)
	})
	spec := runtime.LaunchSpec{AgentArgs: slices.Clone(a.baseArgs)}
	return a.process.Start(ctx, taskID, cwd, spec, options.Limits, protocol, sink)
}

// Send delivers a command to the codex chat of the task.
func (a *AppServerRuntimeAdapter) Send(ctx context.Context, taskID models.TaskID, command models.AgentCommand) error {
	return a.process.Send(ctx, taskID, command)
}

// Stop ends the codex chat of the task and waits for it to end.
func (a *AppServerRuntimeAdapter) Stop(ctx context.Context, taskID models.TaskID) error {
	return a.process.Stop(ctx, taskID)
}

// StopAll stops every live codex chat. It is best effort.
func (a *AppServerRuntimeAdapter) StopAll(ctx context.Context) {
	a.process.StopAll(ctx)
}

// AgentPID returns the OS pid of the codex process of the task, when it is alive.
func (a *AppServerRuntimeAdapter) AgentPID(taskID models.TaskID) (int, bool) {
	return a.process.AgentPID(taskID)
}

// IsRunning reports whether the codex process of the task is alive.
func (a *AppServerRuntimeAdapter) IsRunning(_ context.Context, taskID models.TaskID) bool {
	return a.process.IsRunning(taskID)
}

// Subagents is empty: the subagents of codex are not exposed through this protocol.
func (a *AppServerRuntimeAdapter) Subagents(_ context.Context, _ models.TaskID) []models.SubagentTask {
	return nil
}

// Capabilities returns the capabilities of the codex chat for any task.
func (a *AppServerRuntimeAdapter) Capabilities(_ models.TaskID) models.AgentCapabilities {
	return capabilities()
}

// RuntimeCapabilities returns the capabilities of the codex chat, whichever runtime was requested.
func (a *AppServerRuntimeAdapter) RuntimeCapabilities(_ *models.RuntimeID) models.AgentCapabilities {
	return capabilities()
}
