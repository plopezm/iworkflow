package errors

import "errors"

// Failures of a btw side question.
var (
	// ErrBtwQuestionEmpty is a question that holds nothing once the blanks are trimmed.
	ErrBtwQuestionEmpty = errors.New("the btw question is empty")
	// ErrBtwQuestionTooLong is a question over the allowed size.
	ErrBtwQuestionTooLong = errors.New("the btw question is too long")
	// ErrBtwUnsupported is a task whose agent cannot fork its session for a side question.
	ErrBtwUnsupported = errors.New("this agent does not support btw")
	// ErrBtwNotRunnable is a task with no session to fork (it never started or has no worktree).
	ErrBtwNotRunnable = errors.New("the task has no session to ask about")
	// ErrBtwBusy is a question sent while the answer to the previous one is still being written.
	ErrBtwBusy = errors.New("a btw answer is still being written")
	// ErrBtwQuestionNotFound is a stored question that does not exist, or that belongs to another task.
	ErrBtwQuestionNotFound = errors.New("the btw question does not exist")
)
