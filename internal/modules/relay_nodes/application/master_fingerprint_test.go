package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
)

// fakeMasterIdentity answers the fingerprint of the master certificate, or the error the bridge reports.
type fakeMasterIdentity struct {
	fingerprint string
	err         error
}

func (f *fakeMasterIdentity) Fingerprint(context.Context) (string, error) {
	return f.fingerprint, f.err
}

func TestMasterFingerprintReturnsTheFingerprintOfTheMasterIdentity(t *testing.T) {
	uc := NewMasterFingerprint(&fakeMasterIdentity{fingerprint: goodFingerprint})

	got, err := uc.Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, goodFingerprint, got)
}

func TestMasterFingerprintFailsWhenTheIdentityCannotBeRead(t *testing.T) {
	boom := errors.New("identity not loaded")
	uc := NewMasterFingerprint(&fakeMasterIdentity{err: boom})

	got, err := uc.Execute(context.Background())

	require.ErrorIs(t, err, boom)
	assert.Empty(t, got)
}

// Without an identity port the use case reports the identity as not loaded instead of dereferencing nil.
func TestMasterFingerprintReportsNotLoadedWithoutAnIdentityPort(t *testing.T) {
	uc := NewMasterFingerprint(nil)

	got, err := uc.Execute(context.Background())

	require.ErrorIs(t, err, nerrors.ErrMasterIdentityMissing)
	assert.Empty(t, got)
}

// A nil pointer in the port is the same not-loaded state as a nil port: the use case never calls a method on it.
func TestMasterFingerprintReportsNotLoadedForATypedNilIdentity(t *testing.T) {
	var identity *fakeMasterIdentity

	got, err := NewMasterFingerprint(identity).Execute(context.Background())

	require.ErrorIs(t, err, nerrors.ErrMasterIdentityMissing)
	assert.Empty(t, got)
}

func TestMasterFingerprintRejectsAnEmptyFingerprint(t *testing.T) {
	uc := NewMasterFingerprint(&fakeMasterIdentity{fingerprint: ""})

	got, err := uc.Execute(context.Background())

	require.ErrorIs(t, err, nerrors.ErrMasterIdentityMissing)
	assert.Empty(t, got)
}
