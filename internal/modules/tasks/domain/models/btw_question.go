package models

import "time"

// StoredBtwQuestion is one turn of a btw conversation as it is kept: the question, its answer or failure, and when it was
// asked and ended. ID is the turn's own id. ConversationID names the conversation the turn belongs to: the id of its first
// question, which is also the stable address of the window that shows the conversation.
type StoredBtwQuestion struct {
	ID             string
	ConversationID string
	TaskID         TaskID
	Question       string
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
