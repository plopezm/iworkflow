package bots_test

import (
	"context"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
)

// fakeSubscriptionLogins stands in for the vendor CLIs in the screen tests: its session is signed in, so a save starts no
// sign-in, and the claude CLI of the machine running the tests is never run.
type fakeSubscriptionLogins struct{}

func (fakeSubscriptionLogins) Probe(context.Context, models.ProviderKind) (bool, error) {
	return true, nil
}

func (fakeSubscriptionLogins) Start(context.Context, models.ProviderKind) error { return nil }

func (fakeSubscriptionLogins) Pending(models.ProviderKind) outbound.LoginSnapshot {
	return outbound.LoginSnapshot{}
}

func (fakeSubscriptionLogins) Cancel(models.ProviderKind) error { return berrors.ErrLoginNotPending }

func (fakeSubscriptionLogins) SubmitCode(models.ProviderKind, string) error {
	return berrors.ErrCodeNotAccepted
}

// withSubscriptionLogins adds the sign-in use cases of the providers screen, over the fake CLI, to the use cases of a fixture.
func withSubscriptionLogins(uc inbound.UseCases, repo outbound.ProviderRepository) inbound.UseCases {
	logins := fakeSubscriptionLogins{}
	uc.SubscriptionStatus = application.NewSubscriptionStatus(repo, logins)
	uc.EnsureSubscriptionLogin = application.NewEnsureSubscriptionLogin(repo, logins)
	uc.StartSubscriptionLogin = application.NewStartSubscriptionLogin(repo, logins)
	uc.CancelSubscriptionLogin = application.NewCancelSubscriptionLogin(repo, logins)
	uc.SubmitSubscriptionCode = application.NewSubmitSubscriptionCode(repo, logins)
	return uc
}
