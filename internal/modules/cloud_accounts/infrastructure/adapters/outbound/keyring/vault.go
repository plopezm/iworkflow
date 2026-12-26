// Package keyring implements the secret vault on the operating system keyring (Secret Service on Linux, Keychain on
// macOS, Credential Manager on Windows) through github.com/zalando/go-keyring. Without a keyring nothing is stored: the
// operations fail with errors.ErrKeyringUnavailable.
package keyring

import (
	"context"
	"errors"
	"fmt"
	"time"

	zkeyring "github.com/zalando/go-keyring"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	// service is the keyring service name of every entry of the feature.
	service = "iworkflow-cloud-accounts"
	// defaultTimeout bounds one keyring call. A dbus that never answers must not block a request forever.
	defaultTimeout = 10 * time.Second
)

// allKinds lists the secret kinds an account can hold, so DeleteAccount removes each of them.
var allKinds = []outbound.SecretKind{outbound.SecretClientSecret, outbound.SecretToken, outbound.SecretPassword}

// backend is the keyring API. Tests replace it to simulate a hanging or failing keyring.
type backend struct {
	set func(service, user, password string) error
	get func(service, user string) (string, error)
	del func(service, user string) error
}

func systemBackend() backend {
	return backend{set: zkeyring.Set, get: zkeyring.Get, del: zkeyring.Delete}
}

// Vault stores the secrets of the cloud accounts in the system keyring.
type Vault struct {
	backend backend
	timeout time.Duration
}

var _ outbound.SecretVault = (*Vault)(nil)

// NewVault returns the vault on the system keyring.
func NewVault() *Vault {
	return newVault(systemBackend(), defaultTimeout)
}

func newVault(b backend, timeout time.Duration) *Vault {
	return &Vault{backend: b, timeout: timeout}
}

// Put stores one secret, replacing the previous value. The value must not be empty.
func (v *Vault) Put(ctx context.Context, accountID string, kind outbound.SecretKind, value string) error {
	if value == "" {
		return fmt.Errorf("%w: the secret is empty", cerrors.ErrInvalidAccount)
	}
	_, err := v.call(ctx, func() (string, error) {
		return "", v.backend.set(service, user(accountID, kind), value)
	})
	return err
}

// Get returns one secret, or errors.ErrSecretNotFound when the keyring has no entry for it.
func (v *Vault) Get(ctx context.Context, accountID string, kind outbound.SecretKind) (string, error) {
	return v.call(ctx, func() (string, error) {
		return v.backend.get(service, user(accountID, kind))
	})
}

// DeleteAccount removes every secret of the account. Entries that do not exist are not an error.
func (v *Vault) DeleteAccount(ctx context.Context, accountID string) error {
	var first error
	for _, kind := range allKinds {
		_, err := v.call(ctx, func() (string, error) {
			return "", v.backend.del(service, user(accountID, kind))
		})
		if err != nil && !errors.Is(err, cerrors.ErrSecretNotFound) && first == nil {
			first = err
		}
	}
	return first
}

// call runs one keyring operation with a bound. The library call cannot be cancelled, so when the bound expires the
// goroutine that waits for it stays until the platform answers, and the caller gets an error at once.
func (v *Vault) call(ctx context.Context, op func() (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("keyring call not started: %w", err)
	}
	type outcome struct {
		value string
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := op()
		done <- outcome{value: value, err: err}
	}()
	timer := time.NewTimer(v.timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return result.value, classify(result.err)
	case <-timer.C:
		return "", fmt.Errorf("%w: the keyring did not answer in %s", cerrors.ErrKeyringUnavailable, v.timeout)
	case <-ctx.Done():
		return "", fmt.Errorf("keyring call cancelled: %w", ctx.Err())
	}
}

// classify maps the library errors to domain errors. A keyring error text is kept as the cause, never a secret value.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, zkeyring.ErrNotFound):
		return cerrors.ErrSecretNotFound
	default:
		return fmt.Errorf("%w: %w", cerrors.ErrKeyringUnavailable, err)
	}
}

func user(accountID string, kind outbound.SecretKind) string {
	return accountID + "/" + string(kind)
}
