package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tasksapplication "iworkflow/internal/modules/tasks/application"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// eventsRepo answers the events of a task; the read of the messages uses no other method of the repository.
type eventsRepo struct {
	tasksoutbound.TaskRepository
	events []tasksmodels.TaskEvent
}

// Events returns the stored events, whatever the cursor.
func (r eventsRepo) Events(context.Context, tasksmodels.TaskID, *int64) ([]tasksmodels.TaskEvent, error) {
	return r.events, nil
}

// agentMessage is an event of the agent that is an assistant message, with an error when failure is set.
func agentMessage(text string, failure string) tasksmodels.TaskEvent {
	message := tasksmodels.AssistantMessage{Text: text}
	if failure != "" {
		message.Error = &failure
	}
	return tasksmodels.TaskEvent{Kind: tasksmodels.AgentEventKind{Event: message}}
}

// The bot reads the last messages of a task's agent, oldest first: the other agent events are skipped, a failed message carries its
// error, and the events the agents reported are flushed before the read, so the last message is there.
func TestBotTaskMessagesReadTheLastMessagesOldestFirst(t *testing.T) {
	events := []tasksmodels.TaskEvent{
		agentMessage("first", ""),
		{Kind: tasksmodels.AgentEventKind{Event: tasksmodels.TextDelta{Delta: "partial"}}},
		agentMessage("second", ""),
		agentMessage("third", "the tool failed"),
	}
	flushed := 0
	tasks := &botTasks{
		events: tasksapplication.NewGetTaskEvents(eventsRepo{events: events}),
		flush:  func() { flushed++ },
	}

	got, err := tasks.TaskMessages(context.Background(), botTaskTestID, 2)

	require.NoError(t, err)
	assert.Equal(t, []string{"second", "third\nerror: the tool failed"}, got)
	assert.Equal(t, 1, flushed, "the events are flushed before they are read")
}

// A limit larger than the messages returns all of them, and a task with no agent messages returns none.
func TestBotTaskMessagesWithFewerMessagesThanTheLimit(t *testing.T) {
	tasks := &botTasks{events: tasksapplication.NewGetTaskEvents(eventsRepo{events: []tasksmodels.TaskEvent{agentMessage("only", "")}})}

	got, err := tasks.TaskMessages(context.Background(), botTaskTestID, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"only"}, got)

	silent := &botTasks{events: tasksapplication.NewGetTaskEvents(eventsRepo{})}
	got, err = silent.TaskMessages(context.Background(), botTaskTestID, 10)
	require.NoError(t, err)
	assert.Empty(t, got)
}
