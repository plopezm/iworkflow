package application

import (
	"context"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// subscriptionSession reads the CLI session of a subscription kind. A running sign-in wins; otherwise the CLI is asked. A
// missing CLI and an unreadable status are states, not errors, so the screen can show them beside the provider.
func subscriptionSession(ctx context.Context, logins outbound.SubscriptionLogins, kind models.ProviderKind) (models.SubscriptionSession, error) {
	pending := logins.Pending(kind)
	if pending.Active {
		return models.SubscriptionSession{State: models.SubscriptionSigningIn, URL: pending.URL, AcceptsCode: pending.AcceptsCode}, nil
	}
	loggedIn, err := logins.Probe(ctx, kind)
	switch {
	case errors.Is(err, berrors.ErrCLINotInstalled):
		return models.SubscriptionSession{State: models.SubscriptionNotInstalled}, nil
	case errors.Is(err, berrors.ErrSessionUnreadable):
		return models.SubscriptionSession{State: models.SubscriptionFailed}, nil
	case err != nil:
		return models.SubscriptionSession{}, fmt.Errorf("read the CLI session: %w", err)
	case loggedIn:
		return models.SubscriptionSession{State: models.SubscriptionConnected}, nil
	case pending.Failed:
		return models.SubscriptionSession{State: models.SubscriptionFailed}, nil
	default:
		return models.SubscriptionSession{State: models.SubscriptionNotConnected}, nil
	}
}

// subscriptionProvider loads a provider and refuses one that does not sign in through a CLI.
func subscriptionProvider(ctx context.Context, providers outbound.ProviderRepository, id string) (models.Provider, error) {
	provider, err := providers.GetProvider(ctx, id)
	if err != nil {
		return models.Provider{}, fmt.Errorf("subscription provider: %w", err)
	}
	if !models.IsSubscription(provider.Kind()) {
		return models.Provider{}, fmt.Errorf("subscription provider: %w: %s does not sign in through a CLI", berrors.ErrInvalidProvider, provider.Kind())
	}
	return provider, nil
}

// SubscriptionStatus reads the CLI session of a subscription provider.
type SubscriptionStatus struct {
	providers outbound.ProviderRepository
	logins    outbound.SubscriptionLogins
}

// NewSubscriptionStatus builds the use case.
func NewSubscriptionStatus(providers outbound.ProviderRepository, logins outbound.SubscriptionLogins) *SubscriptionStatus {
	return &SubscriptionStatus{providers: providers, logins: logins}
}

// Execute fails with ErrProviderNotFound or ErrInvalidProvider.
func (u *SubscriptionStatus) Execute(ctx context.Context, providerID string) (models.SubscriptionSession, error) {
	provider, err := subscriptionProvider(ctx, u.providers, providerID)
	if err != nil {
		return models.SubscriptionSession{}, err
	}
	return subscriptionSession(ctx, u.logins, provider.Kind())
}

// StartSubscriptionLogin starts the sign-in of a subscription provider, unless one already runs. A missing CLI is reported
// as the state, not as an error.
type StartSubscriptionLogin struct {
	providers outbound.ProviderRepository
	logins    outbound.SubscriptionLogins
}

// NewStartSubscriptionLogin builds the use case.
func NewStartSubscriptionLogin(providers outbound.ProviderRepository, logins outbound.SubscriptionLogins) *StartSubscriptionLogin {
	return &StartSubscriptionLogin{providers: providers, logins: logins}
}

// Execute returns the session after the attempt. It fails with ErrProviderNotFound or ErrInvalidProvider.
func (u *StartSubscriptionLogin) Execute(ctx context.Context, providerID string) (models.SubscriptionSession, error) {
	provider, err := subscriptionProvider(ctx, u.providers, providerID)
	if err != nil {
		return models.SubscriptionSession{}, err
	}
	if err := startSubscriptionLogin(ctx, u.logins, provider.Kind()); err != nil {
		return models.SubscriptionSession{}, err
	}
	return subscriptionSession(ctx, u.logins, provider.Kind())
}

// startSubscriptionLogin starts the sign-in unless one runs. The states that are not errors of the caller are swallowed here:
// a running sign-in (the answer is the same) and a missing CLI (the session says so).
func startSubscriptionLogin(ctx context.Context, logins outbound.SubscriptionLogins, kind models.ProviderKind) error {
	err := logins.Start(ctx, kind)
	switch {
	case err == nil, errors.Is(err, berrors.ErrLoginInProgress), errors.Is(err, berrors.ErrCLINotInstalled):
		return nil
	default:
		return fmt.Errorf("start the sign-in: %w", err)
	}
}

// EnsureSubscriptionLogin is run after a subscription provider is saved: with no active session it starts the sign-in by
// itself. A CLI that already holds a login starts nothing. A provider of another kind is left alone.
type EnsureSubscriptionLogin struct {
	providers outbound.ProviderRepository
	logins    outbound.SubscriptionLogins
}

// NewEnsureSubscriptionLogin builds the use case.
func NewEnsureSubscriptionLogin(providers outbound.ProviderRepository, logins outbound.SubscriptionLogins) *EnsureSubscriptionLogin {
	return &EnsureSubscriptionLogin{providers: providers, logins: logins}
}

// Execute fails with ErrProviderNotFound, or with the error of a sign-in that could not start.
func (u *EnsureSubscriptionLogin) Execute(ctx context.Context, providerID string) error {
	provider, err := u.providers.GetProvider(ctx, providerID)
	if err != nil {
		return fmt.Errorf("ensure the sign-in: %w", err)
	}
	if !models.IsSubscription(provider.Kind()) {
		return nil
	}
	if u.logins.Pending(provider.Kind()).Active {
		return nil
	}
	loggedIn, err := u.logins.Probe(ctx, provider.Kind())
	switch {
	case errors.Is(err, berrors.ErrCLINotInstalled), errors.Is(err, berrors.ErrSessionUnreadable):
		// A CLI that is missing, or whose status cannot be read, is not a missing login: nothing starts, the session says which.
		return nil
	case err != nil:
		return fmt.Errorf("ensure the sign-in: read the CLI session: %w", err)
	case loggedIn:
		return nil
	}
	if err := startSubscriptionLogin(ctx, u.logins, provider.Kind()); err != nil {
		return fmt.Errorf("ensure the sign-in: %w", err)
	}
	return nil
}

// CancelSubscriptionLogin ends the running sign-in of a subscription provider. Nothing running is not an error: the answer is
// the session that results.
type CancelSubscriptionLogin struct {
	providers outbound.ProviderRepository
	logins    outbound.SubscriptionLogins
}

// NewCancelSubscriptionLogin builds the use case.
func NewCancelSubscriptionLogin(providers outbound.ProviderRepository, logins outbound.SubscriptionLogins) *CancelSubscriptionLogin {
	return &CancelSubscriptionLogin{providers: providers, logins: logins}
}

// Execute fails with ErrProviderNotFound or ErrInvalidProvider.
func (u *CancelSubscriptionLogin) Execute(ctx context.Context, providerID string) (models.SubscriptionSession, error) {
	provider, err := subscriptionProvider(ctx, u.providers, providerID)
	if err != nil {
		return models.SubscriptionSession{}, err
	}
	if err := u.logins.Cancel(provider.Kind()); err != nil && !errors.Is(err, berrors.ErrLoginNotPending) {
		return models.SubscriptionSession{}, fmt.Errorf("cancel the sign-in: %w", err)
	}
	return subscriptionSession(ctx, u.logins, provider.Kind())
}

// SubmitSubscriptionCode sends the code the user pasted from the browser. It is refused unless the CLI waits for one.
type SubmitSubscriptionCode struct {
	providers outbound.ProviderRepository
	logins    outbound.SubscriptionLogins
}

// NewSubmitSubscriptionCode builds the use case.
func NewSubmitSubscriptionCode(providers outbound.ProviderRepository, logins outbound.SubscriptionLogins) *SubmitSubscriptionCode {
	return &SubmitSubscriptionCode{providers: providers, logins: logins}
}

// Execute fails with ErrProviderNotFound, ErrInvalidProvider, ErrCodeNotAccepted or ErrLoginNotPending. The code is never
// part of an error.
func (u *SubmitSubscriptionCode) Execute(ctx context.Context, providerID string, code string) (models.SubscriptionSession, error) {
	provider, err := subscriptionProvider(ctx, u.providers, providerID)
	if err != nil {
		return models.SubscriptionSession{}, err
	}
	if err := u.logins.SubmitCode(provider.Kind(), code); err != nil {
		return models.SubscriptionSession{}, fmt.Errorf("send the code: %w", err)
	}
	return subscriptionSession(ctx, u.logins, provider.Kind())
}
