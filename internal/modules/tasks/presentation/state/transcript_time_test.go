package state_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestOnlyMessagesCarryTheTimeOfTheirEvent(t *testing.T) {
	start := time.Date(2026, 12, 24, 19, 52, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	agent := func(minutes int, event models.AgentEvent) models.TaskEvent {
		return models.TaskEvent{Kind: models.AgentEventKind{Event: event}, CreatedAt: at(minutes)}
	}
	events, err := dto.TranscriptEventsFromDomain([]models.TaskEvent{
		agent(0, models.UserMessage{Text: "hi"}),
		agent(1, models.AssistantMessage{Text: "hello"}),
		agent(2, models.ToolStarted{CallID: "c1", ToolName: "bash"}),
		agent(3, models.ToolFinished{CallID: "c1", ToolName: "bash"}),
		agent(4, models.ToolFinished{CallID: "c2", ToolName: "read"}),
		agent(5, models.Notice{Level: "info", Message: "note"}),
		{Kind: models.StatusKind(models.TaskStatus("working"), nil), CreatedAt: at(6)},
		agent(7, models.ProcessExited{}),
	})
	require.NoError(t, err)

	var times []time.Time
	for _, item := range state.FoldTranscript(events).Items {
		if message, ok := item.(state.MessageItem); ok {
			times = append(times, message.Time())
		}
	}

	// Tools, notices, status changes and the exit show no time.
	assert.Equal(t, []time.Time{at(0), at(1)}, times)
}
