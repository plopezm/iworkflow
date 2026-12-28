package doctext

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext/doctexttest"
)

// TestPDFChildIsKilledAtTheDeadlineOrOnCancel: the PDF yields text when it finishes, so only a kill can fail the call.
func TestPDFChildIsKilledAtTheDeadlineOrOnCancel(t *testing.T) {
	data := doctexttest.FlatePDF(t, strings.NewReader("BT (ok) Tj ET "+strings.Repeat("q ", 2<<20)))
	_, err := extractPDFIsolated(context.Background(), data, 50*time.Millisecond)
	assert.ErrorIs(t, err, cerrors.ErrNotText)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = extractPDFIsolated(ctx, data, time.Minute)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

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
