package pi

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The answer of a fork is the text deltas of its assistant message, and its usage is the tokens of every assistant
// message it wrote. An assistant message that stopped with an error fails the answer with its message.
func TestBtwParserStreamsTheTextDeltasOfTheAnswer(t *testing.T) {
	parser := newBtwParser()

	var events []models.BtwEvent
	for _, line := range []string{
		`{"type":"session","version":3,"id":"s","cwd":"/w"}`,
		`{"type":"agent_start"}`,
		`{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_start","contentIndex":0}}`,
		`{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hola "}}`,
		`{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"thinking_delta","contentIndex":1,"delta":"pensando"}}`,
		`{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"mundo"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","usage":{"input":120,"output":7,"totalTokens":127}}}`,
		`{"type":"agent_settled","aborted":false}`,
	} {
		events = append(events, parser.feed(line)...)
	}

	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("Hola "), models.NewBtwDelta("mundo")}, events)
	assert.True(t, parser.emitted)
	assert.Equal(t, 127, parser.tokens, "the tokens are input plus output, as claude reports them")
	assert.Empty(t, parser.failure)
}

func TestBtwParserFailsAnAssistantMessageThatStoppedWithAnError(t *testing.T) {
	parser := newBtwParser()

	parser.feed(`{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"Unknown provider: claude-bridge\nat stack","usage":{"input":0,"output":0}}}`)

	assert.Equal(t, "Unknown provider: claude-bridge", parser.failure, "only the first line of the error reaches the thread")
}

// pi retries an assistant message that failed. The retry that succeeds is the answer, so the failure of the first try does
// not fail the question.
func TestBtwParserEndsAsSuccessWhenARetrySucceeds(t *testing.T) {
	parser := newBtwParser()

	var events []models.BtwEvent
	for _, line := range []string{
		`{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"overloaded","usage":{"input":1,"output":0}}}`,
		`{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hola"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","usage":{"input":2,"output":3}}}`,
	} {
		events = append(events, parser.feed(line)...)
	}

	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("Hola")}, events)
	assert.Empty(t, parser.failure, "the successful retry replaces the failure of the first try")
	assert.Equal(t, 6, parser.tokens, "the tokens of the failed try are still spent")
}

// Text already streamed cannot be taken back, so a retry after it would be appended to the truncated try.
func TestBtwParserStaysFailedWhenTheFailedTryHadStreamedText(t *testing.T) {
	parser := newBtwParser()

	var events []models.BtwEvent
	for _, line := range []string{
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Ho"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"overloaded"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hola"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop"}}`,
	} {
		events = append(events, parser.feed(line)...)
	}

	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("Ho")}, events, "the retry is not glued to the truncated text")
	assert.Equal(t, "overloaded", parser.failure)
}

func TestBtwParserIgnoresRecordsThatAreNotTheAnswer(t *testing.T) {
	parser := newBtwParser()

	for _, line := range []string{
		"", "not json", `{"type":"tool_execution_start","toolCallId":"c","toolName":"read","args":{}}`,
		`{"type":"message_end","message":{"role":"user","content":"hola"}}`,
	} {
		assert.Empty(t, parser.feed(line), "line %q", line)
	}
	assert.False(t, parser.emitted)
	assert.Equal(t, 0, parser.tokens)
}
