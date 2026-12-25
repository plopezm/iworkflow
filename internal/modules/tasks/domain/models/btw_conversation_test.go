package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

func TestBtwConversationStreamingIsItsLastTurn(t *testing.T) {
	tests := []struct {
		name  string
		turns []models.BtwTurnStatus
		want  bool
	}{
		{name: "no turns is not streaming", turns: nil, want: false},
		{name: "last turn streaming", turns: []models.BtwTurnStatus{models.BtwTurnDone, models.BtwTurnStreaming}, want: true},
		{name: "last turn done", turns: []models.BtwTurnStatus{models.BtwTurnStreaming, models.BtwTurnDone}, want: false},
		{name: "last turn failed", turns: []models.BtwTurnStatus{models.BtwTurnFailed}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conversation := models.BtwConversation{ID: "q1", Turns: statusTurns(tc.turns)}
			assert.Equal(t, tc.want, conversation.Streaming())
		})
	}
}

// Only the answered turns are history: a failed or streaming turn is not sent to a follow-up, and the order is kept.
func TestBtwConversationAnsweredKeepsTheDoneTurnsInOrder(t *testing.T) {
	conversation := models.BtwConversation{ID: "q1", Turns: statusTurns([]models.BtwTurnStatus{
		models.BtwTurnDone, models.BtwTurnFailed, models.BtwTurnDone, models.BtwTurnStreaming,
	})}

	answered := conversation.Answered()

	assert.Len(t, answered, 2)
	assert.Equal(t, "t0", answered[0].ID)
	assert.Equal(t, "t2", answered[1].ID)
}

// statusTurns builds one stored turn per status, with ids t0, t1, ...
func statusTurns(statuses []models.BtwTurnStatus) []models.StoredBtwQuestion {
	turns := make([]models.StoredBtwQuestion, 0, len(statuses))
	for i, status := range statuses {
		turns = append(turns, models.StoredBtwQuestion{ID: "t" + string(rune('0'+i)), ConversationID: "q1", Status: status})
	}
	return turns
}

// The composed prompt carries the history, so only what the user types is capped.
func TestBtwQuestionLengthCapAppliesOnlyToTypedText(t *testing.T) {
	long := strings.Repeat("x", models.MaxBtwQuestionRunes+1)

	assert.Equal(t, long, models.BtwQuestionFromPrompt(long).String())
	_, err := models.NewBtwQuestion(long)
	assert.Error(t, err)
}
