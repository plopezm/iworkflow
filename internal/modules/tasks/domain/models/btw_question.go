package models

import "time"

// StoredBtwQuestion is a btw question of a task as it is kept: the question, its answer or failure, and when it was
// asked and ended. ID is stable: it names the question in the list, in its answer tab and in the store.
type StoredBtwQuestion struct {
	ID       string
	TaskID   TaskID
	Question string
	// Answer holds the text of the answer once it ended; a failed answer keeps the text it had written.
	Answer string
	// Status is BtwTurnStreaming while the answer is written, then BtwTurnDone or BtwTurnFailed.
	Status BtwTurnStatus
	// Error holds the message of a failed question; empty otherwise.
	Error   string
	AskedAt time.Time
	// EndedAt is when the answer ended; nil while the question is streaming.
	EndedAt *time.Time
}
