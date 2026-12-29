package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"iworkflow/internal/core/clilogin"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// subscriptionProbeTimeout bounds the status command of a CLI: it only reads local state.
const subscriptionProbeTimeout = 30 * time.Second

// loginFlow is how one runtime signs in through its CLI: the commands, the text the CLI prints when it waits for a pasted
// code, and how its status answer is read.
type loginFlow struct {
	// runnerName names the CLI for the login runner. It is the name the bot providers use too, so one sign-in runs per CLI.
	runnerName string
	login      []string
	status     []string
	codePrompt string
	parse      func([]byte) (loggedIn bool, ok bool)
	// statusOnStderr says the CLI answers its status on stderr, with stdout empty.
	statusOnStderr bool
}

// loginFlows are the sign-ins of the runtimes with a subscription: `claude auth login --claudeai` and `codex login`, the
// browser sign-ins the official CLIs run. The CLIs keep the credentials: iworkflow never reads them.
var loginFlows = map[models.AgentRuntime]loginFlow{
	models.RuntimeClaude: {
		runnerName: "claude",
		login:      []string{"auth", "login", "--claudeai"},
		status:     []string{"auth", "status"},
		codePrompt: "Paste code here",
		parse:      parseClaudeStatus,
	},
	models.RuntimeCodex: {
		runnerName:     "codex",
		login:          []string{"login"},
		status:         []string{"login", "status"},
		parse:          parseCodexStatus,
		statusOnStderr: true,
	},
}

// subscriptionEnvNames are the variables a sign-in CLI runs with: where it finds its own login and config, and nothing else.
// API keys and tokens of the environment are left out, so the CLI signs in with its subscription.
var subscriptionEnvNames = map[string]struct{}{
	"PATH": {}, "HOME": {}, "USER": {}, "LOGNAME": {}, "LANG": {}, "TERM": {}, "TMPDIR": {}, "SHELL": {},
	"XDG_CONFIG_HOME": {}, "XDG_DATA_HOME": {}, "XDG_CACHE_HOME": {}, "CLAUDE_CONFIG_DIR": {}, "CODEX_HOME": {},
}

// SubscriptionSessionAdapter runs the CLI sign-ins of the runtimes with a subscription through the login runner the
// composition root owns, so the bot providers and the agent settings share the one sign-in per CLI.
type SubscriptionSessionAdapter struct {
	runner   *clilogin.Runner
	bins     map[models.AgentRuntime]string
	lookPath func(string) (string, error)
}

var _ outbound.SubscriptionSessionPort = (*SubscriptionSessionAdapter)(nil)

// NewSubscriptionSessionAdapter builds the adapter over the runner and the executable of each runtime.
func NewSubscriptionSessionAdapter(runner *clilogin.Runner, bins map[models.AgentRuntime]string) *SubscriptionSessionAdapter {
	copied := make(map[models.AgentRuntime]string, len(bins))
	for runtime, bin := range bins {
		copied[runtime] = bin
	}
	return &SubscriptionSessionAdapter{runner: runner, bins: copied, lookPath: exec.LookPath}
}

// flowOf returns the sign-in of the runtime and the resolved executable of its CLI.
func (a *SubscriptionSessionAdapter) flowOf(runtime models.AgentRuntime) (loginFlow, string, error) {
	flow, ok := loginFlows[runtime]
	if !ok {
		return loginFlow{}, "", fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	bin := a.bins[runtime]
	if bin == "" {
		return loginFlow{}, "", fmt.Errorf("%w: %s", agenterrors.ErrCLINotInstalled, runtime)
	}
	resolved, err := a.lookPath(bin)
	if err != nil {
		return loginFlow{}, "", fmt.Errorf("%w: %w", agenterrors.ErrCLINotInstalled, err)
	}
	return flow, resolved, nil
}

// Probe runs the status command of the CLI. Its answer decides; the exit status is not trusted alone.
func (a *SubscriptionSessionAdapter) Probe(ctx context.Context, runtime models.AgentRuntime) (bool, error) {
	flow, bin, err := a.flowOf(runtime)
	if err != nil {
		return false, err
	}
	read := clilogin.Output
	if flow.statusOnStderr {
		read = clilogin.OutputStderr
	}
	out, runErr := read(ctx, bin, flow.status, subscriptionEnv(os.Environ()), subscriptionProbeTimeout)
	if loggedIn, ok := flow.parse(out); ok {
		return loggedIn, nil
	}
	if runErr != nil {
		return false, fmt.Errorf("%w: %w", agenterrors.ErrSessionUnreadable, runErr)
	}
	return false, agenterrors.ErrSessionUnreadable
}

// Start runs the sign-in. It returns ErrLoginInProgress while another one of the same CLI runs. The request that starts it
// does not own it: the runner ends it on cancel, on timeout or on shutdown.
//
//nolint:contextcheck // the sign-in outlives the request that starts it; the runner owns it (see the doc above)
func (a *SubscriptionSessionAdapter) Start(_ context.Context, runtime models.AgentRuntime) error {
	flow, bin, err := a.flowOf(runtime)
	if err != nil {
		return err
	}
	err = a.runner.Start(clilogin.Spec{
		Key:        flow.runnerName,
		Binary:     bin,
		Args:       flow.login,
		Env:        subscriptionEnv(os.Environ()),
		Timeout:    clilogin.DefaultTimeout,
		CodePrompt: flow.codePrompt,
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, clilogin.ErrBusy):
		return fmt.Errorf("%w: %w", agenterrors.ErrLoginInProgress, err)
	default:
		return fmt.Errorf("start the %s sign-in: %w", flow.runnerName, err)
	}
}

// Progress reports the sign-in of the runtime. A runtime without a subscription has none.
func (a *SubscriptionSessionAdapter) Progress(runtime models.AgentRuntime) outbound.LoginProgress {
	flow, ok := loginFlows[runtime]
	if !ok {
		return outbound.LoginProgress{}
	}
	snap := a.runner.Snapshot(flow.runnerName)
	return outbound.LoginProgress{
		Active:      snap.Active,
		URL:         snap.URL,
		AcceptsCode: snap.AcceptsCode,
		Failed:      snap.Outcome == clilogin.OutcomeFailed || snap.Outcome == clilogin.OutcomeTimedOut,
	}
}

// Cancel ends the sign-in of the runtime.
func (a *SubscriptionSessionAdapter) Cancel(runtime models.AgentRuntime) error {
	flow, ok := loginFlows[runtime]
	if !ok {
		return fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	if err := a.runner.Cancel(flow.runnerName); err != nil {
		if errors.Is(err, clilogin.ErrNotActive) {
			return fmt.Errorf("%w: %w", agenterrors.ErrLoginNotPending, err)
		}
		return fmt.Errorf("cancel the %s sign-in: %w", flow.runnerName, err)
	}
	return nil
}

// SubmitCode sends the pasted code to the sign-in of the runtime.
func (a *SubscriptionSessionAdapter) SubmitCode(runtime models.AgentRuntime, code string) error {
	flow, ok := loginFlows[runtime]
	if !ok {
		return fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	err := a.runner.SubmitCode(flow.runnerName, code)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, clilogin.ErrNoCodePrompt):
		return fmt.Errorf("%w: %w", agenterrors.ErrCodeNotAccepted, err)
	case errors.Is(err, clilogin.ErrNotActive):
		return fmt.Errorf("%w: %w", agenterrors.ErrLoginNotPending, err)
	default:
		return fmt.Errorf("send the code: %w", err)
	}
}

// parseClaudeStatus reads the JSON answer of `claude auth status`: its loggedIn field, which must be a boolean. An answer
// without it (or with null) says nothing about the session, so it is unreadable, never signed out. The account is never read.
func parseClaudeStatus(out []byte) (bool, bool) {
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(bytes.TrimSpace(out), &status) != nil || status.LoggedIn == nil {
		return false, false
	}
	return *status.LoggedIn, true
}

// parseCodexStatus reads the text answer of `codex login status`, line by line as the bot provider does. Only a ChatGPT
// sign-in ("Logged in using ChatGPT") is a subscription session. An API key login ("Logged in using ...", "API key
// configured ...") and "Not logged in" are readable and not connected. Text with no status line is unreadable.
func parseCodexStatus(out []byte) (bool, bool) {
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

// subscriptionEnv keeps the variables of env that a sign-in CLI needs, and drops the rest.
func subscriptionEnv(env []string) []string {
	kept := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		if _, wanted := subscriptionEnvNames[name]; wanted || strings.HasPrefix(name, "LC_") {
			kept = append(kept, entry)
		}
	}
	return kept
}
