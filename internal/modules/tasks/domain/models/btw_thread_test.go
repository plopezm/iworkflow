package models_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

func TestBtwThreadStreaming(t *testing.T) {
	tests := []struct {
		name  string
		turns []models.BtwTurn
		want  bool
	}{
		{name: "no turns is not streaming", turns: nil, want: false},
		{name: "last turn streaming", turns: []models.BtwTurn{
			{Question: "a", Status: models.BtwTurnDone}, {Question: "b", Status: models.BtwTurnStreaming},
		}, want: true},
		{name: "last turn done", turns: []models.BtwTurn{
			{Question: "a", Status: models.BtwTurnStreaming}, {Question: "b", Status: models.BtwTurnDone},
		}, want: false},
		{name: "last turn failed", turns: []models.BtwTurn{
			{Question: "a", Status: models.BtwTurnFailed, Error: "boom"},
		}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			thread := models.BtwThread{ForkedAt: time.Date(2026, 1, 2, 14, 32, 0, 0, time.UTC), Turns: tc.turns}
			assert.Equal(t, tc.want, thread.Streaming())
		})
	}
}

func TestBtwQuestionFromPromptKeepsComposedText(t *testing.T) {
	// The composed prompt carries the history of the thread, so it may be longer than a typed question.
	composed := strings.Repeat("x", models.MaxBtwQuestionRunes+1)
	question := models.BtwQuestionFromPrompt(composed)
	assert.Equal(t, composed, question.String())
}

func TestNewBtwQuestionStillRejectsLongTypedText(t *testing.T) {
	// The cap stays on what the user types: only the composed prompt skips it.
	_, err := models.NewBtwQuestion(strings.Repeat("x", models.MaxBtwQuestionRunes+1))
	require.Error(t, err)
}
