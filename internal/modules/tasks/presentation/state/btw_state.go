package state

import (
	"strconv"
	"strings"
)

// BtwStatus is where one turn of the btw thread stands.
type BtwStatus string

const (
	// BtwStreaming is a turn whose answer is still arriving.
	BtwStreaming BtwStatus = "streaming"
	// BtwDone is a turn that was answered in full.
	BtwDone BtwStatus = "done"
	// BtwFailed is a turn that could not be answered; its Error says why.
	BtwFailed BtwStatus = "failed"
)

// BtwTurnView is one question of the btw thread and what came back for it. Answer grows while the turn streams.
type BtwTurnView struct {
	Question string
	Answer   string
	Status   BtwStatus
	Error    string
}

// BtwThreadView is the ghost thread of a task: the side questions asked since it was forked, and what they cost. It
// lives only on the server; the page shows it and nothing is written to the task. Turns empty means there is no thread.
// Streaming says a turn is still arriving, which is when the thread polls itself. The three paths are the routes of
// the thread; a zero path falls back to BtwPath.
type BtwThreadView struct {
	TaskID      string
	ForkedAt    string
	Turns       []BtwTurnView
	Streaming   bool
	Tokens      int
	AskPath     string
	PollPath    string
	DiscardPath string
}

// BtwPath is the route of the btw thread of a task: the question is posted to it, the thread is read from it and
// discarded through it.
func BtwPath(taskID string) string {
	return "/tasks/" + taskID + "/btw"
}

// BtwThreadID is the id of the thread element of a task. The thread, its placeholder and every answer to a question
// carry it, so one swap replaces the other.
func BtwThreadID(taskID string) string {
	return "btw-thread-" + taskID
}

// Empty reports whether there is no thread to show, which is when the placeholder is rendered.
func (v BtwThreadView) Empty() bool {
	return len(v.Turns) == 0
}

// MessageCount is the number of messages of the thread: each turn is a question and an answer.
func (v BtwThreadView) MessageCount() int {
	return 2 * len(v.Turns)
}

// HasAnswer reports whether any turn has an answer to copy or to move to the composer.
func (v BtwThreadView) HasAnswer() bool {
	for _, turn := range v.Turns {
		if turn.Answer != "" {
			return true
		}
	}
	return false
}

// Poll is the route the streaming thread asks for again.
func (v BtwThreadView) Poll() string {
	if v.PollPath != "" {
		return v.PollPath
	}
	return BtwPath(v.TaskID)
}

// Discard is the route the thread is discarded through.
func (v BtwThreadView) Discard() string {
	if v.DiscardPath != "" {
		return v.DiscardPath
	}
	return BtwPath(v.TaskID)
}

// BtwTokensLabel is the token count of the thread as the footer shows it: the plain number below a thousand, and
// thousands with one decimal and a decimal comma above ("1,2k").
func BtwTokensLabel(tokens int) string {
	if tokens < 1000 {
		return strconv.Itoa(tokens)
	}
	return strings.Replace(strconv.FormatFloat(float64(tokens)/1000, 'f', 1, 64), ".", ",", 1) + "k"
}
