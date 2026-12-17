package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/preferences/application"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
)

func TestSaveListenAddressStoresAValidAddress(t *testing.T) {
	repository := newFakeRepository()

	saved, err := application.NewSaveListenAddress(repository).Execute(context.Background(), "192.168.1.59")

	require.NoError(t, err)
	require.Equal(t, "192.168.1.59", saved.String())
	require.Equal(t, "192.168.1.59", repository.listenAddress.String())
}

func TestSaveListenAddressRejectsInvalidAddressesWithoutTouchingStorage(t *testing.T) {
	repository := newFakeRepository()

	_, err := application.NewSaveListenAddress(repository).Execute(context.Background(), "127.0.0.1")

	var invalid *domainerrors.InvalidAddressError
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, 0, repository.writes)
}

func TestSaveListenAddressPropagatesStorageErrors(t *testing.T) {
	repository := newFakeRepository()
	repository.writeErr = errStorage

	_, err := application.NewSaveListenAddress(repository).Execute(context.Background(), "0.0.0.0")

	require.ErrorIs(t, err, errStorage)
}
