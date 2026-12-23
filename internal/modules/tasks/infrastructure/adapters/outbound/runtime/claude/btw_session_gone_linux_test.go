//go:build linux

package claude

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// goneMessage is the text claude prints on stderr when a resumed session no longer exists.
const goneMessage = "echo 'No conversation found with session ID: 3f2c9d1e-aa' >&2"

// askWithSession runs one Ask with the given stored session and returns the events in arrival order and the error of Ask.
func askWithSession(t *testing.T, adapter *StreamRuntimeAdapter, sessionID string) ([]models.BtwEvent, error) {
	t.Helper()
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	var events []models.BtwEvent
	err = adapter.Ask(context.Background(), taskID, t.TempDir(), sessionID, mustQuestion(t, "¿qué hay?"), func(event models.BtwEvent) {
		events = append(events, event)
	})
	return events, err
}

// A stored session that claude no longer has, failing before any answer streamed, is reported as gone: the use case then
// forgets it and asks again without one. Nothing is sent to the sink, so the retry starts from the same empty turn.
func TestBtwAskReportsAGoneSessionWhenTheForkStreamedNothing(t *testing.T) {
	program := writeFakeClaude(t, "case \"$*\" in *--resume=*) "+goneMessage+"; exit 1 ;; esac; exit 0")
	adapter := newForkAdapter(t, program)

	events, err := askWithSession(t, adapter, "3f2c9d1e-aa")

	require.ErrorIs(t, err, werrors.ErrBtwSessionGone)
	assert.Empty(t, events, "a gone session emits no terminal event: the retry answers the turn")
}

// Once an answer streamed, the failure is the answer's own: it is not reported as gone, so it is not retried.
func TestBtwAskKeepsTheFailureWhenTheGoneSessionAlreadyStreamed(t *testing.T) {
	delta := `printf '%s\n' '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hola"}}}'`
	program := writeFakeClaude(t, "case \"$*\" in *--resume=*) "+delta+"; "+goneMessage+"; exit 1 ;; esac; exit 0")
	adapter := newForkAdapter(t, program)

	events, err := askWithSession(t, adapter, "3f2c9d1e-aa")

	require.NoError(t, err)
	require.GreaterOrEqual(t, len(events), 2)
	assert.Equal(t, models.BtwDelta, events[0].Kind)
	assert.Equal(t, "hola", events[0].Text)
	assert.Equal(t, models.BtwFailed, events[len(events)-1].Kind)
}

// Without a stored session there is nothing to forget: the same message is a plain failure, never a gone session.
func TestBtwAskDoesNotReportAGoneSessionWhenNoSessionWasResumed(t *testing.T) {
	program := writeFakeClaude(t, goneMessage+"; exit 1")
	adapter := newForkAdapter(t, program)

	events, err := askWithSession(t, adapter, "")

	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, models.BtwFailed, events[0].Kind)
}
