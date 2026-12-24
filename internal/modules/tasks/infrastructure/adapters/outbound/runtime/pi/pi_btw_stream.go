package pi

import (
	"encoding/json"
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	// btwFailedAnswer is the message of an assistant message that ended with an error and said nothing about it.
	btwFailedAnswer = "la respuesta falló"
	// btwFailureRunes bounds the message kept for a failed assistant message.
	btwFailureRunes = 300
)

// btwParser turns the JSON records of one fork into btw events. Each fork gets its own parser. The text of the answer
// is the text deltas of its assistant messages, streamed as they come; the usage is the tokens of every assistant
// message the fork wrote.
type btwParser struct {
	// emitted is set once some non-empty text was streamed.
	emitted bool
	// tokens is the input plus output tokens of the assistant messages.
	tokens int
	// failure is the first line of the error of the last assistant message, when it stopped with an error or was aborted.
	failure string
	// streaming is set while the current assistant message has streamed text.
	streaming bool
	// truncated is set when a message failed after streaming text. That text cannot be taken back, so the answer stays
	// failed and the text of a retry is not appended to it.
	truncated bool
}

func newBtwParser() *btwParser {
	return &btwParser{}
}

// btwRecord is the part of a pi record the answer needs. Every other record, and every field not listed, is ignored.
type btwRecord struct {
	Type                  string `json:"type"`
	AssistantMessageEvent struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	} `json:"assistantMessageEvent"`
	Message struct {
		Role         string `json:"role"`
		StopReason   string `json:"stopReason"`
		ErrorMessage string `json:"errorMessage"`
		Usage        struct {
			Input  int `json:"input"`
			Output int `json:"output"`
		} `json:"usage"`
	} `json:"message"`
}

// feed returns the events of one line, in order: a text delta of an assistant message, and nothing for the other records.
// A line that is not JSON is not part of the answer and produces nothing.
func (p *btwParser) feed(line string) []models.BtwEvent {
	var record btwRecord
	if json.Unmarshal([]byte(line), &record) != nil {
		return nil
	}
	switch record.Type {
	case "message_update":
		delta := record.AssistantMessageEvent.Delta
		if record.AssistantMessageEvent.Type != "text_delta" || delta == "" || p.truncated {
			return nil
		}
		p.emitted = true
		p.streaming = true
		return []models.BtwEvent{models.NewBtwDelta(delta)}
	case "message_end":
		if record.Message.Role != "assistant" {
			return nil
		}
		p.tokens += record.Message.Usage.Input + record.Message.Usage.Output
		// pi retries a failed assistant message: a message that did not stop with an error after a failed one is the
		// retry that answers, so the failure of the first try is cleared.
		if stopped := record.Message.StopReason; stopped == "error" || stopped == "aborted" {
			p.failure = failureLine(record.Message.ErrorMessage)
			p.truncated = p.truncated || p.streaming
		} else if !p.truncated {
			p.failure = ""
		}
		p.streaming = false
	}
	return nil
}

// failureLine keeps the first line of an error, bounded, so a stack trace never reaches the thread.
func failureLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return btwFailedAnswer
	}
	if runes := []rune(line); len(runes) > btwFailureRunes {
		return string(runes[:btwFailureRunes]) + "…"
	}
	return line
}
