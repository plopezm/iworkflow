package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
)

// bashSchema is the JSON Schema of the bash arguments.
const bashSchema string = `{"type":"object","properties":{"command":{"type":"string","description":"Shell command, run with /bin/sh -c in the bot's directory (at /bot in a sandbox) with a clean environment."},"timeout_seconds":{"type":"integer","minimum":1,"maximum":600,"description":"Kill the command after this many seconds. Default 60."}},"required":["command"]}`

// newBashTool offers bash: one command through the guard's executor, in the bot's directory.
func newBashTool(actor string, executor *guard.Executor, roots guard.RootLookup) *botTool {
	return &botTool{
		name:        nameBash,
		description: "Run a shell command in the bot's directory. Returns exit code, stdout and stderr (capped). Commands run in an OS sandbox when one is available, with the bot's directory at /bot; otherwise each command needs the user's permission. Use relative paths. A sandboxed command has no network access: use http_request for web requests.",
		toolset:     models.ToolBash,
		schema:      json.RawMessage(bashSchema),
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Command        string `json:"command"`
				TimeoutSeconds int    `json:"timeout_seconds"`
				// AllowNetwork is refused, never run: a sandbox with network shares this machine's network, so a command could reach the
				// app's own listener and answer its permission requests. Web requests go through http_request, which checks every address.
				AllowNetwork bool `json:"allow_network"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.AllowNetwork {
				return "", errors.New("bash has no network access: a command with network could reach this machine, the app included; use http_request for web requests")
			}
			if strings.TrimSpace(in.Command) == "" {
				return "", errors.New("command is required")
			}
			if in.TimeoutSeconds < 0 || in.TimeoutSeconds > maxBashTimeoutSeconds {
				return "", fmt.Errorf("timeout_seconds must be between 1 and %d", maxBashTimeoutSeconds)
			}
			root, err := roots(ctx, actor)
			if err != nil {
				return "", fmt.Errorf("find the bot's directory: %w", err)
			}
			res, err := executor.Run(ctx, guard.Spec{
				Actor:   actor,
				Root:    root,
				Command: in.Command,
				Timeout: time.Duration(in.TimeoutSeconds) * time.Second,
			})
			if err != nil {
				return "", commandDenial(err)
			}
			return formatResult(res), nil
		},
	}
}

// commandDenial is the model-facing error for a command the guard did not allow to run.
func commandDenial(err error) error {
	var required *guard.PermissionRequiredError
	if errors.As(err, &required) {
		return fmt.Errorf("the command was not run: the user's permission is needed (pending request %s) because it would run without an OS sandbox; do not retry it in a loop", required.PendingID)
	}
	if errors.Is(err, guard.ErrDenied) {
		return errors.New("the command was denied by the user; do not retry it")
	}
	return fmt.Errorf("the command could not run: %w", err)
}

// formatResult renders what the command produced for the model.
func formatResult(res guard.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "exit_code: %d\n", res.ExitCode)
	fmt.Fprintf(&b, "sandboxed: %t\n", res.Sandboxed)
	fmt.Fprintf(&b, "timed_out: %t\n", res.TimedOut)
	fmt.Fprintf(&b, "output_truncated: %t\n", res.Truncated)
	b.WriteString("stdout:\n")
	b.WriteString(res.Stdout)
	if res.Stdout != "" && !strings.HasSuffix(res.Stdout, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("stderr:\n")
	b.WriteString(res.Stderr)
	if res.Stderr != "" && !strings.HasSuffix(res.Stderr, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}
