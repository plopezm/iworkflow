package claude

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	// btwReadBufferBytes is the size of the reader buffer. A longer line is read in pieces, so the buffer does not bound it.
	btwReadBufferBytes = 64 << 10
	// btwMessageRunes bounds the text of a failure message taken from the fork.
	btwMessageRunes = 300
)

// forEachLine calls emit with every line of r, without its line ending. A line longer than max bytes is discarded
// whole: memory never holds more than max bytes of one line, and reading goes on with the next line.
func forEachLine(r io.Reader, max int, emit func(line string)) error {
	reader := bufio.NewReaderSize(r, btwReadBufferBytes)
	var line []byte
	// skipping is set while the pieces of an oversized line are read and dropped.
	skipping := false
	for {
		piece, isPrefix, err := reader.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read btw line: %w", err)
		}
		if !skipping {
			if len(line)+len(piece) > max {
				skipping = true
				line = nil
			} else {
				line = append(line, piece...)
			}
		}
		if isPrefix {
			continue
		}
		if !skipping {
			emit(string(line))
		}
		line = line[:0]
		skipping = false
	}
}

// btwStreamParser turns the stream-json records of one fork into btw events. Each fork gets its own parser.
type btwStreamParser struct {
	// streamed is set once a text delta arrived. The assistant messages then repeat that text, so they are not used.
	streamed bool
	// emitted is set once some non-empty text was emitted, so an answer without text is an empty answer.
	emitted bool
	// fallback is the text of the assistant messages, used once when the fork streamed no deltas.
	fallback strings.Builder
	// finished is set by the result record. Later records belong to nothing and are ignored.
	finished bool
}

func newBtwStreamParser() *btwStreamParser {
	return &btwStreamParser{}
}

// feed returns the events of one line, in order. The result record ends the answer: its event is the last one the
// parser produces for the fork, and the lines after it are ignored. Lines that are not records, and records the answer
// does not need (hooks, system, user, rate limits, thinking, subagent output), produce nothing.
func (p *btwStreamParser) feed(line string) []models.BtwEvent {
	if p.finished {
		return nil
	}
	record, ok := parseRecord(line)
	if !ok {
		return nil
	}
	// Output of a subagent carries the id of the tool that started it: it is not part of the answer.
	if member(record, "parent_tool_use_id") != nil {
		return nil
	}
	switch stringOf(record, "type") {
	case "stream_event":
		return p.delta(record)
	case "assistant":
		p.collect(record)
		return nil
	case "result":
		return p.result(record)
	default:
		return nil
	}
}

// delta turns a text delta of a partial message into a btw delta. Other deltas (thinking, tool input) are ignored.
func (p *btwStreamParser) delta(record map[string]any) []models.BtwEvent {
	event := member(record, "event")
	if stringOf(event, "type") != "content_block_delta" {
		return nil
	}
	delta := member(event, "delta")
	if stringOf(delta, "type") != "text_delta" {
		return nil
	}
	p.streamed = true
	text := stringOf(delta, "text")
	if text == "" {
		return nil
	}
	p.emitted = true
	return []models.BtwEvent{models.NewBtwDelta(text)}
}

// collect keeps the text of an assistant message, for the case where the fork did not stream partial messages.
func (p *btwStreamParser) collect(record map[string]any) {
	for _, block := range contentBlocks(record) {
		if stringOf(block, "type") == "text" {
			p.fallback.WriteString(stringOf(block, "text"))
		}
	}
}

// result ends the answer. An error result fails with its message. A successful one emits the collected text when no
// delta came, then is done with the tokens of its usage; without any text it fails as an empty answer.
func (p *btwStreamParser) result(record map[string]any) []models.BtwEvent {
	p.finished = true
	subtype, hasSubtype := stringMember(record, "subtype")
	if boolMember(record, "is_error") || (hasSubtype && subtype != "success") {
		return []models.BtwEvent{models.NewBtwFailed(resultFailure(record, subtype))}
	}
	var events []models.BtwEvent
	if !p.streamed && p.fallback.Len() > 0 {
		events = append(events, models.NewBtwDelta(p.fallback.String()))
		p.emitted = true
	}
	if !p.emitted {
		return []models.BtwEvent{models.NewBtwFailed("la respuesta llegó vacía")}
	}
	return append(events, models.NewBtwDone(usageTokens(record)))
}

// resultFailure is the message of an error result: its text when it has one, otherwise its subtype.
func resultFailure(record map[string]any, subtype string) string {
	if text := briefText(stringOf(record, "result")); text != "" {
		return text
	}
	if subtype != "" {
		return "el fork terminó con error (" + subtype + ")"
	}
	return "el fork terminó con error"
}

// usageTokens is the input plus the output tokens of the result. A result without usage counts zero.
func usageTokens(record map[string]any) int {
	usage := member(record, "usage")
	var total int64
	for _, key := range []string{"input_tokens", "output_tokens"} {
		if count := integerMember(usage, key); count != nil {
			total += *count
		}
	}
	return int(total)
}

// briefText returns the first non-blank line of text, bounded in runes, for a message shown to the user.
func briefText(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return truncateChars(trimmed, btwMessageRunes)
		}
	}
	return ""
}
