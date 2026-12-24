package pi

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The session of a pi agent is asked once at start with get_state, and its reply reports the session file the task
// forks later (AgentSessionChanged carries it).

func TestPiCodecAsksForTheSessionStateAtStart(t *testing.T) {
	codec := newPiCodec(newSubagentStore())

	lines := codec.Start()

	require.Len(t, lines, 1)
	var record map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &record))
	assert.Equal(t, "get_state", record["type"])
	assert.NotEmpty(t, record["id"], "the reply is correlated by the id of the request")
}

func TestPiCodecReportsTheSessionFileOfTheStateReply(t *testing.T) {
	codec := newPiCodec(newSubagentStore())
	line := `{"id":"x","type":"response","command":"get_state","success":true,"data":{"sessionId":"abc123","sessionFile":"/home/u/.pi/agent/sessions/w/abc123.jsonl","isStreaming":false}}`

	events := codec.Decode(models.TaskID{}, line)

	assert.Equal(t, []models.AgentEvent{models.AgentSessionChanged{SessionRef: "/home/u/.pi/agent/sessions/w/abc123.jsonl"}}, events)
}

func TestPiCodecReportsNoSessionWhenTheStateReplyHasNoSessionFile(t *testing.T) {
	codec := newPiCodec(newSubagentStore())
	line := `{"id":"x","type":"response","command":"get_state","success":true,"data":{"sessionId":"abc123"}}`

	events := codec.Decode(models.TaskID{}, line)

	for _, event := range events {
		_, changed := event.(models.AgentSessionChanged)
		assert.False(t, changed, "a reply without a session file must not replace the stored session: %+v", events)
	}
}

func TestPiCodecReportsNoSessionForAFailedStateReply(t *testing.T) {
	codec := newPiCodec(newSubagentStore())
	line := `{"id":"x","type":"response","command":"get_state","success":false,"error":"no model"}`

	events := codec.Decode(models.TaskID{}, line)

	for _, event := range events {
		_, changed := event.(models.AgentSessionChanged)
		assert.False(t, changed, "a failed reply carries no session: %+v", events)
	}
}

// The state reply is the handshake of btw, not something the user asked for: a rejected one shows no notice in the main
// agent's log, and the session stored before is kept.
func TestPiCodecShowsNoNoticeForARejectedStateReply(t *testing.T) {
	codec := newPiCodec(newSubagentStore())
	line := `{"id":"session-state","type":"response","command":"get_state","success":false,"error":"no model"}`

	events := codec.Decode(models.TaskID{}, line)

	assert.Empty(t, events, "a rejected get_state shows no notice: %+v", events)
}
