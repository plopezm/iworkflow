package models

// BtwTurnStatus tells where the answer of a side question stands.
type BtwTurnStatus string

const (
	// BtwTurnStreaming is an answer still being written.
	BtwTurnStreaming BtwTurnStatus = "streaming"
	// BtwTurnDone is an answer that ended.
	BtwTurnDone BtwTurnStatus = "done"
	// BtwTurnFailed is an answer that ended with an error.
	BtwTurnFailed BtwTurnStatus = "failed"
)

// BtwConversation is the window of side questions of a task: its first question names it (ID is that question's id),
// and each follow-up asked in the window is one more turn. Turns are oldest first. The turns are stored, so the history a
// follow-up is asked with is read from the store, and a conversation outlives the process that answered it.
type BtwConversation struct {
	ID     string
	TaskID TaskID
	Turns  []StoredBtwQuestion
}

// Streaming reports whether the last turn is still being written.
func (c BtwConversation) Streaming() bool {
	last := len(c.Turns) - 1
	return last >= 0 && c.Turns[last].Status == BtwTurnStreaming
}

// Answered returns the turns that ended with an answer, oldest first. A failed turn is not history.
func (c BtwConversation) Answered() []StoredBtwQuestion {
	var answered []StoredBtwQuestion
	for _, turn := range c.Turns {
		if turn.Status == BtwTurnDone {
			answered = append(answered, turn)
		}
	}
	return answered
}

// BtwQuestionFromPrompt wraps a prompt the use case composed from a validated question and the history of its
// conversation. The length cap of NewBtwQuestion applies to what the user typed; the composed prompt is bounded by the
// builder that makes it, so it is not capped again.
func BtwQuestionFromPrompt(prompt string) BtwQuestion {
	return BtwQuestion{text: prompt}
}
