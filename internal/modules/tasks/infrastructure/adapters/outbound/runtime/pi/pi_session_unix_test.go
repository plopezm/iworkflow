//go:build unix

package pi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A real process answers the get_state request sent at start with its session file, and the adapter hands that
// session to the sink, so the task can follow it. The fake agent reads its first stdin line and replies once.
func TestPiRpcRuntimeReportsTheSessionFileItStartsWith(t *testing.T) {
	const reply = `{"id":"session-state","type":"response","command":"get_state","success":true,"data":{"sessionFile":"/work/session.jsonl"}}`
	adapter := NewRpcRuntimeAdapterWithCommand("sh", []string{"-c", "read line; printf '%s\\n' '" + reply + "'; sleep 30"})
	adapter.WithStopTimeout(testStopTimeout)
	sink := newCollectingSink()
	taskID, err := models.NewTaskID()
	require.NoError(t, err)

	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	t.Cleanup(func() { _ = adapter.Stop(context.Background(), taskID) })

	require.Eventually(t, func() bool {
		for _, event := range sink.snapshot() {
			if _, changed := event.(models.AgentSessionChanged); changed {
				return true
			}
		}
		return false
	}, testWait, testPollEvery)
	assert.Contains(t, sink.snapshot(), models.AgentEvent(models.AgentSessionChanged{SessionRef: "/work/session.jsonl"}))
}
