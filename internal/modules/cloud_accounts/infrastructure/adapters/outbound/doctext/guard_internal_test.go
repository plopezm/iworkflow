package doctext

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

func TestGuardMapsParserPanicsToNotText(t *testing.T) {
	text, err := guarded(func() (string, error) {
		panic("index out of range [7] with length 3")
	})
	assert.Empty(t, text)
	assert.ErrorIs(t, err, cerrors.ErrNotText)
	assert.NotContains(t, err.Error(), "index out of range", "the panic value never reaches the caller")
}

func TestGuardKeepsTheLimitErrorOfAStop(t *testing.T) {
	limit := fmt.Errorf("%w: the text exceeds %d bytes", cerrors.ErrTooLarge, 1)
	text, err := guarded(func() (string, error) {
		panic(stop{err: limit})
	})
	assert.Empty(t, text)
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestGuardPassesResultsThrough(t *testing.T) {
	text, err := guarded(func() (string, error) { return "texto", nil })
	assert.NoError(t, err)
	assert.Equal(t, "texto", text)
}
