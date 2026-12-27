package errors_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

func TestSendOutcomeUnknownIsAProviderFailureThatSaysNotToRetry(t *testing.T) {
	assert.ErrorIs(t, cerrors.ErrSendOutcomeUnknown, cerrors.ErrProvider, "an unknown outcome is still a provider failure")
	assert.NotErrorIs(t, cerrors.ErrProvider, cerrors.ErrSendOutcomeUnknown, "a plain provider failure is a definite one")
	assert.ErrorContains(t, cerrors.ErrSendOutcomeUnknown, "may have been sent")
	assert.ErrorContains(t, cerrors.ErrSendOutcomeUnknown, "do not retry before checking the sent folder")
}
