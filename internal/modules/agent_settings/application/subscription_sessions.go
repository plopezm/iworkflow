package application

import (
	"context"
	"errors"
	"fmt"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// SubscriptionSessions reads and drives the CLI sign-in of the runtimes that have a subscription (Claude Code and Codex).
type SubscriptionSessions struct {
	port outbound.SubscriptionSessionPort
}

// NewSubscriptionSessions builds the use cases over the sign-in port.
func NewSubscriptionSessions(port outbound.SubscriptionSessionPort) *SubscriptionSessions {
	return &SubscriptionSessions{port: port}
}

// Read returns the session of the runtime: a sign-in in progress first, then the status the CLI reports.
func (s *SubscriptionSessions) Read(ctx context.Context, runtime models.AgentRuntime) (models.SubscriptionSession, error) {
	if !runtime.HasSubscriptionLogin() {
		return models.SubscriptionSession{}, fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	progress := s.port.Progress(runtime)
	session := models.SubscriptionSession{Runtime: runtime}
	if progress.Active {
		session.State = models.SubscriptionSigningIn
		session.URL = progress.URL
		session.AcceptsCode = progress.AcceptsCode
		return session, nil
	}
	loggedIn, err := s.port.Probe(ctx, runtime)
	switch {
	case errors.Is(err, agenterrors.ErrCLINotInstalled):
		session.State = models.SubscriptionNotInstalled
	case err != nil:
		session.State = models.SubscriptionFailed
		session.Failure = agenterrors.ErrSessionUnreadable.Error()
	case loggedIn:
		session.State = models.SubscriptionConnected
	case progress.Failed:
		session.State = models.SubscriptionFailed
	default:
		session.State = models.SubscriptionNotConnected
	}
	return session, nil
}

// Start runs the sign-in of the runtime. A runtime without a subscription has none to start.
func (s *SubscriptionSessions) Start(ctx context.Context, runtime models.AgentRuntime) error {
	if !runtime.HasSubscriptionLogin() {
		return fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	return s.port.Start(ctx, runtime) //nolint:wrapcheck // port errors are domain errors; passed unchanged
}

// Cancel ends the sign-in of the runtime.
func (s *SubscriptionSessions) Cancel(runtime models.AgentRuntime) error {
	if !runtime.HasSubscriptionLogin() {
		return fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	return s.port.Cancel(runtime) //nolint:wrapcheck // port errors are domain errors; passed unchanged
}

// SubmitCode sends the pasted code to the sign-in of the runtime.
func (s *SubscriptionSessions) SubmitCode(runtime models.AgentRuntime, code string) error {
	if !runtime.HasSubscriptionLogin() {
		return fmt.Errorf("%w: %s", agenterrors.ErrNotSubscription, runtime)
	}
	return s.port.SubmitCode(runtime, code) //nolint:wrapcheck // port errors are domain errors; passed unchanged
}
