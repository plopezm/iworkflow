package models

import (
	"strings"
	"unicode/utf8"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// MaxBtwQuestionRunes bounds one btw question.
const MaxBtwQuestionRunes = 4000

// BtwQuestion is a validated side question: trimmed, non-empty and bounded.
type BtwQuestion struct {
	text string
}

// NewBtwQuestion validates a raw question.
func NewBtwQuestion(raw string) (BtwQuestion, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return BtwQuestion{}, werrors.ErrBtwQuestionEmpty
	}
	if utf8.RuneCountInString(text) > MaxBtwQuestionRunes {
		return BtwQuestion{}, werrors.ErrBtwQuestionTooLong
	}
	return BtwQuestion{text: text}, nil
}

// String returns the question text.
func (q BtwQuestion) String() string { return q.text }

// BtwEventKind tells what a BtwEvent carries.
type BtwEventKind int

const (
	// BtwDelta is a piece of the answer.
	BtwDelta BtwEventKind = iota + 1
	// BtwDone ends the answer; Tokens is the usage of the fork, zero when the agent does not report it.
	BtwDone
	// BtwFailed ends the answer with an error message.
	BtwFailed
)

// Terminal reports whether no event follows this one.
func (k BtwEventKind) Terminal() bool { return k == BtwDone || k == BtwFailed }

// BtwEvent is one step of the answer to a side question.
type BtwEvent struct {
	Kind   BtwEventKind
	Text   string
	Tokens int
}

// NewBtwDelta is a piece of the answer.
func NewBtwDelta(text string) BtwEvent { return BtwEvent{Kind: BtwDelta, Text: text} }

// NewBtwDone ends the answer.
func NewBtwDone(tokens int) BtwEvent { return BtwEvent{Kind: BtwDone, Tokens: tokens} }

// NewBtwFailed ends the answer with an error.
func NewBtwFailed(message string) BtwEvent { return BtwEvent{Kind: BtwFailed, Text: message} }
