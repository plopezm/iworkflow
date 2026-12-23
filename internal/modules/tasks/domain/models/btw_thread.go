package models

import "time"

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

// BtwTurn is one question of the thread and its answer. ID is the id of the stored question.
type BtwTurn struct {
	ID       string
	Question string
	Answer   string
	Status   BtwTurnStatus
	// Error holds the message of a failed turn; empty otherwise.
	Error string
}

// BtwThread is the in-memory side conversation of a task: it is the follow-up context of the composer and lives while the
// task has it open. Its questions and answers are also stored (see StoredBtwQuestion).
type BtwThread struct {
	// ForkedAt is when the first question forked the session of the task.
	ForkedAt time.Time
	Turns    []BtwTurn
	// Tokens is the usage reported by the finished forks of the thread, zero when the agent does not report it.
	Tokens int
}

// Streaming reports whether the last turn is still being written.
func (t BtwThread) Streaming() bool {
	last := len(t.Turns) - 1
	return last >= 0 && t.Turns[last].Status == BtwTurnStreaming
}

// BtwQuestionFromPrompt wraps a prompt the use case composed from a validated question and the history of its
// thread. The length cap of NewBtwQuestion applies to what the user typed; the composed prompt is bounded by the
// builder that makes it, so it is not capped again.
func BtwQuestionFromPrompt(prompt string) BtwQuestion {
	return BtwQuestion{text: prompt}
}
