package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"iworkflow/internal/core/clilogin"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// probeTimeout bounds the status command of a CLI: it only reads local state.
const probeTimeout = 30 * time.Second

// cliLogin is how one subscription kind signs in: the CLI, its sign-in and status commands, the text the CLI prints when it
// waits for a pasted code, the environment its commands run with, and how its status answer is read.
type cliLogin struct {
	key        string
	binary     string
	login      []string
	status     []string
	codePrompt string
	env        func([]string) []string
	// parse reads the status answer: loggedIn, and ok when the answer says either way.
	parse func([]byte) (loggedIn bool, ok bool)
	// statusOnStderr says the CLI answers its status on stderr, with stdout empty.
	statusOnStderr bool
}

// claudeLogin is `claude auth login --claudeai`, the official OAuth sign-in of the Claude subscription. The CLI opens the
// browser of the machine it runs on, prints the link and reads the code the browser shows, from stdin.
var claudeLogin = cliLogin{
	key:        "claude",
	binary:     claudeBinary,
	login:      []string{"auth", "login", "--claudeai"},
	status:     []string{"auth", "status"},
	codePrompt: "Paste code here",
	env:        claudeEnv,
	parse:      parseClaudeStatus,
}

// codexLogin is `codex login`, the browser sign-in of the ChatGPT subscription. The CLI runs a local callback server on the
// machine it runs on and prints the link; it takes no pasted code, so the screen offers no code field.
var codexLogin = cliLogin{
	key:    "codex",
	binary: codexBinary,
	login:  []string{"login"},
	status: []string{"login", "status"},
	env:    codexEnv,
	parse:  parseCodexStatus,
	// `codex login status` answers on stderr: its stdout is empty.
	statusOnStderr: true,
}

// loginFor returns the sign-in of a subscription kind.
func loginFor(kind models.ProviderKind) (cliLogin, error) {
	switch kind {
	case models.KindClaudeCode:
		return claudeLogin, nil
	case models.KindCodex:
		return codexLogin, nil
	default:
		return cliLogin{}, fmt.Errorf("%w: %s does not sign in through a CLI", berrors.ErrInvalidProvider, kind)
	}
}

// SubscriptionLogins runs the CLI sign-ins of the subscription providers through the shared login runner. The CLI runs
// with the same filtered environment as the chat calls, so it finds the login the user already has.
type SubscriptionLogins struct {
	runner   *clilogin.Runner
	lookPath func(string) (string, error)
}

// NewSubscriptionLogins builds the adapter over the runner the composition root owns, so Close stops its logins too.
func NewSubscriptionLogins(runner *clilogin.Runner) *SubscriptionLogins {
	return &SubscriptionLogins{runner: runner, lookPath: exec.LookPath}
}

// Probe runs the status command of the CLI. Its JSON answer carries loggedIn; the exit status is not trusted alone, because
// a CLI with no login exits non-zero while it still answers. The answer's other fields (account, email) are never read.
func (s *SubscriptionLogins) Probe(ctx context.Context, kind models.ProviderKind) (bool, error) {
	cli, err := loginFor(kind)
	if err != nil {
		return false, err
	}
	binary, err := s.lookPath(cli.binary)
	if err != nil {
		return false, fmt.Errorf("%w: %w", berrors.ErrCLINotInstalled, err)
	}
	read := clilogin.Output
	if cli.statusOnStderr {
		read = clilogin.OutputStderr
	}
	out, runErr := read(ctx, binary, cli.status, cli.env(os.Environ()), probeTimeout)
	if loggedIn, ok := cli.parse(out); ok {
		return loggedIn, nil
	}
	if runErr != nil {
		return false, fmt.Errorf("%w: %w", berrors.ErrSessionUnreadable, runErr)
	}
	return false, berrors.ErrSessionUnreadable
}

// parseClaudeStatus reads the JSON answer of `claude auth status`: loggedIn is the field of that name. An answer that does not
// say it (missing, null, or not a boolean) is unreadable, not signed out: a missing field must never start a sign-in.
func parseClaudeStatus(out []byte) (bool, bool) {
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(bytes.TrimSpace(out), &status) != nil || status.LoggedIn == nil {
		return false, false
	}
	return *status.LoggedIn, true
}

// Start runs the sign-in. It returns ErrLoginInProgress while another one of the same CLI runs. The context of the request is
// not passed on: the sign-in outlives the request and the runner ends it on cancel, timeout or shutdown.
//
//nolint:contextcheck // the sign-in is owned by the runner, not by the request that starts it (see the doc above)
func (s *SubscriptionLogins) Start(_ context.Context, kind models.ProviderKind) error {
	cli, err := loginFor(kind)
	if err != nil {
		return err
	}
	binary, err := s.lookPath(cli.binary)
	if err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrCLINotInstalled, err)
	}
	err = s.runner.Start(clilogin.Spec{
		Key:        cli.key,
		Binary:     binary,
		Args:       cli.login,
		Env:        cli.env(os.Environ()),
		Timeout:    clilogin.DefaultTimeout,
		CodePrompt: cli.codePrompt,
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, clilogin.ErrBusy):
		return fmt.Errorf("%w: %w", berrors.ErrLoginInProgress, err)
	default:
		return fmt.Errorf("start the %s sign-in: %w", cli.key, err)
	}
}

// Pending reports the sign-in of the kind. A failed one is one that exited with an error or timed out.
func (s *SubscriptionLogins) Pending(kind models.ProviderKind) outbound.LoginSnapshot {
	cli, err := loginFor(kind)
	if err != nil {
		return outbound.LoginSnapshot{}
	}
	snap := s.runner.Snapshot(cli.key)
	return outbound.LoginSnapshot{
		Active:      snap.Active,
		URL:         snap.URL,
		AcceptsCode: snap.AcceptsCode,
		Failed:      snap.Outcome == clilogin.OutcomeFailed || snap.Outcome == clilogin.OutcomeTimedOut,
	}
}

// Cancel ends the sign-in of the kind.
func (s *SubscriptionLogins) Cancel(kind models.ProviderKind) error {
	cli, err := loginFor(kind)
	if err != nil {
		return err
	}
	if err := s.runner.Cancel(cli.key); err != nil {
		if errors.Is(err, clilogin.ErrNotActive) {
			return fmt.Errorf("%w: %w", berrors.ErrLoginNotPending, err)
		}
		return fmt.Errorf("cancel the %s sign-in: %w", cli.key, err)
	}
	return nil
}

// SubmitCode sends the pasted code to the sign-in of the kind.
func (s *SubscriptionLogins) SubmitCode(kind models.ProviderKind, code string) error {
	cli, err := loginFor(kind)
	if err != nil {
		return err
	}
	err = s.runner.SubmitCode(cli.key, code)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, clilogin.ErrNoCodePrompt):
		return fmt.Errorf("%w: %w", berrors.ErrCodeNotAccepted, err)
	case errors.Is(err, clilogin.ErrNotActive):
		return fmt.Errorf("%w: %w", berrors.ErrLoginNotPending, err)
	default:
		return fmt.Errorf("send the code: %w", err)
	}
}
