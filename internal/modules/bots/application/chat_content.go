package application

import (
	"html"
	"regexp"
	"strings"
)

// Notes are the system messages a chat records to say how a turn ended. Their content is one of these codes; the failed note
// adds ": " and the error text. The screen names each code in the page's language, so the stored text is a code, not prose.
const (
	// NoteStopped is an answer the user stopped.
	NoteStopped = "stopped"
	// NoteInterrupted is an answer cut short because iworkflow shut down.
	NoteInterrupted = "interrupted"
	// NoteEmpty is an answer with no text.
	NoteEmpty = "empty"
	// NoteFailed is an answer that failed; the detail after the code is the error.
	NoteFailed = "failed"
)

// ParseNote reads a note the chat recorded: its code, and the detail after ": " when there is one. ok is false for any other
// text.
func ParseNote(content string) (code string, detail string, ok bool) {
	code, detail, _ = strings.Cut(content, ": ")
	switch code {
	case NoteStopped, NoteInterrupted, NoteEmpty, NoteFailed:
		return code, detail, true
	}
	return "", "", false
}

// toolOutputHead matches the opening of a stored tool output: the name and the status written by toolOutput.
var toolOutputHead = regexp.MustCompile(`^<tool_output name="([^"]*)" status="([^"]*)"`)

// ParseToolOutput reads the name and the status of a stored tool output. ok is false for any other message.
func ParseToolOutput(content string) (name string, status string, ok bool) {
	match := toolOutputHead.FindStringSubmatch(content)
	if match == nil {
		return "", "", false
	}
	return html.UnescapeString(match[1]), html.UnescapeString(match[2]), true
}
