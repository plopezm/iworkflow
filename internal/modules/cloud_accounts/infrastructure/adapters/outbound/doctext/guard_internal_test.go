package doctext

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext/doctexttest"
)

// TestPDFChildIsKilledAtTheDeadlineOrOnCancel: the PDF yields text when it finishes, so only a kill can fail the call.
func TestPDFChildIsKilledAtTheDeadlineOrOnCancel(t *testing.T) {
	data := doctexttest.FlatePDF(t, strings.NewReader("BT (ok) Tj ET "+strings.Repeat("q ", 2<<20)))
	_, err := extractIsolated(context.Background(), kindPDF, data, 50*time.Millisecond)
	assert.ErrorIs(t, err, cerrors.ErrNotText)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = extractIsolated(ctx, kindPDF, data, time.Minute)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

// A .docx body is parsed in the same kind of child, so the same kill applies to it.
func TestDocxChildIsKilledAtTheDeadlineOrOnCancel(t *testing.T) {
	// About 20 MiB of empty elements: little text and a small archive, but more XML than a child parses within 50 ms.
	data := doctexttest.DOCX(t, strings.Repeat("<x/>", 5<<20))
	_, err := extractIsolated(context.Background(), kindDocx, data, 50*time.Millisecond)
	assert.ErrorIs(t, err, cerrors.ErrNotText)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = extractIsolated(ctx, kindDocx, data, time.Minute)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

// A child that cannot start is a host failure: the document is not known to be unreadable.
func TestChildThatCannotStartIsAHostFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-reader")
	_, err := runChild(context.Background(), missing, kindDocx, []byte("x"), time.Second)
	assert.ErrorIs(t, err, cerrors.ErrReaderUnavailable)
	assert.NotErrorIs(t, err, cerrors.ErrNotText)
	assert.Contains(t, err.Error(), "try again")
}

// A child that exits with a code the protocol never uses is a host failure too.
func TestChildWithAnUnexpectedExitCodeIsAHostFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test uses a POSIX false binary")
	}
	falseBin, err := exec.LookPath("false")
	require.NoError(t, err)
	_, err = runChild(context.Background(), falseBin, kindDocx, []byte("x"), time.Second)
	assert.ErrorIs(t, err, cerrors.ErrReaderUnavailable)
	assert.NotErrorIs(t, err, cerrors.ErrNotText)
}

// The child gets its own deadline a little above the parent's timeout, so it ends itself if the parent cannot kill it.
func TestChildDeadlineIsSlightlyAboveTheParentTimeout(t *testing.T) {
	env := childEnvFor(kindPDF, 20*time.Second)
	assert.Contains(t, env, childEnv+"=pdf")
	var deadline time.Duration
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, childDeadlineEnv+"="); ok {
			parsed, err := time.ParseDuration(value)
			require.NoError(t, err)
			deadline = parsed
		}
	}
	assert.Greater(t, deadline, 20*time.Second)
	assert.LessOrEqual(t, deadline, 20*time.Second+5*time.Second)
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
