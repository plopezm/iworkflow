package keyring

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// A hanging secret service (dbus that never answers) must not block the caller forever.
func TestAHangingKeyringCallIsBoundedByTheTimeout(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	hanging := func(string, string) (string, error) { <-block; return "", nil }
	vault := newVault(backend{
		set: func(string, string, string) error { <-block; return nil },
		get: hanging,
		del: func(string, string) error { <-block; return nil },
	}, 50*time.Millisecond)

	started := time.Now()
	_, err := vault.Get(context.Background(), "acc-1", outbound.SecretToken)

	require.Error(t, err)
	assert.ErrorIs(t, err, cerrors.ErrKeyringUnavailable)
	assert.Less(t, time.Since(started), 2*time.Second, "the caller returns at the bound")
}

func TestKeyringErrorsKeepTheirCauseOutOfTheSecretValue(t *testing.T) {
	failing := errors.New("dbus: connection refused")
	vault := newVault(backend{
		set: func(string, string, string) error { return failing },
		get: func(string, string) (string, error) { return "", failing },
		del: func(string, string) error { return failing },
	}, time.Second)

	err := vault.Put(context.Background(), "acc-1", outbound.SecretPassword, "value-xyz")

	assert.ErrorIs(t, err, cerrors.ErrKeyringUnavailable)
	assert.ErrorIs(t, err, failing)
	assert.NotContains(t, err.Error(), "value-xyz")
}
