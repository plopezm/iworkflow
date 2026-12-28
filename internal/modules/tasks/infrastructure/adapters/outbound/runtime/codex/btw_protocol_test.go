package codex

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// btwFeed decodes each line of the fork the way the runner does (Decode, then TakeOutgoing) and returns the events and the
// lines the codec wrote, in order.
func btwFeed(p *btwProtocol, lines ...string) ([]models.BtwEvent, []string) {
	var events []models.BtwEvent
	var out []string
	for _, line := range lines {
		events = append(events, p.Decode(line)...)
		out = append(out, p.TakeOutgoing()...)
	}
	return events, out
}

// btwHandshake returns a codec whose fork is open: initialize, initialized and thread/fork answered with the thread forkID.
func btwHandshake(t *testing.T, forkID string) *btwProtocol {
	t.Helper()
	p := newBtwProtocol("/wt", "thr-main", "¿qué pasó?")
	require.Len(t, p.Start(), 1)
	btwFeed(p, `{"id":1,"result":{}}`)
	btwFeed(p, `{"id":2,"result":{"thread":{"id":"`+forkID+`"}}}`)
	return p
}

// A fork starts after the handshake: the chat thread is forked ephemerally, read-only, with approvals asked and never
// accepted, and the question is the turn of the fork, which is not the chat thread.
func TestBtwForksTheChatThreadEphemerallyAndAsksTheQuestionOnTheFork(t *testing.T) {
	p := newBtwProtocol("/wt", "thr-main", "¿qué pasó?")
	start := p.Start()
	require.Len(t, start, 1)
	assert.Equal(t, "initialize", message(t, start[0])["method"])

	_, out := btwFeed(p, `{"id":1,"result":{}}`)
	require.Len(t, out, 2)
	assert.Equal(t, `{"method":"initialized"}`, out[0])
	fork := requestNamed(t, out, "thread/fork")
	assert.Equal(t, "thr-main", fork["threadId"])
	assert.Equal(t, "/wt", fork["cwd"])
	assert.Equal(t, true, fork["ephemeral"], "the fork is not saved")
	assert.Equal(t, true, fork["excludeTurns"], "the fork starts without the chat history in the answer")
	assert.Equal(t, "read-only", fork["sandbox"])
	assert.Equal(t, "untrusted", fork["approvalPolicy"], "only what codex runs alone; anything else asks, and the ask is declined")

	_, out = btwFeed(p, `{"id":2,"result":{"thread":{"id":"thr-fork"}}}`)
	turn := requestNamed(t, out, "turn/start")
	assert.Equal(t, "thr-fork", turn["threadId"], "the question goes to the fork, never to the chat thread")
	assert.Equal(t, []any{map[string]any{"type": "text", "text": "¿qué pasó?"}}, turn["input"])
	assert.Equal(t, "untrusted", turn["approvalPolicy"])
	assert.Equal(t, map[string]any{"type": "readOnly"}, turn["sandboxPolicy"])
}

// The answer streams as deltas of the fork, and the turn that completes ends it with done.
func TestBtwStreamsTheAnswerAndEndsDone(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p,
		`{"method":"item/agentMessage/delta","params":{"threadId":"thr-fork","delta":"hola"}}`,
		`{"method":"item/agentMessage/delta","params":{"threadId":"thr-fork","delta":" mundo"}}`,
		`{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"completed"}}}`,
	)
	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("hola"), models.NewBtwDelta(" mundo"), models.NewBtwDone(0)}, events)
	assert.True(t, p.Done())
	assert.True(t, p.Streamed())
}

// A message that arrives without deltas is the answer, once.
func TestBtwUsesTheCompletedMessageWhenNoDeltaCame(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p,
		`{"method":"item/completed","params":{"threadId":"thr-fork","item":{"type":"agentMessage","id":"m1","text":"respuesta"}}}`,
		`{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"completed"}}}`,
	)
	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("respuesta"), models.NewBtwDone(0)}, events)
}

// A turn that completes with no text is an empty answer, which fails.
func TestBtwEmptyAnswerFails(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p, `{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"completed"}}}`)
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("la respuesta llegó vacía")}, events)
}

// Notifications of another thread are not part of the fork and are ignored.
func TestBtwIgnoresNotificationsOfOtherThreads(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p, `{"method":"item/agentMessage/delta","params":{"threadId":"thr-main","delta":"ajeno"}}`)
	assert.Empty(t, events)
	assert.False(t, p.Streamed())
}

// An approval is declined, and a request the fork does not serve is refused with method not found.
func TestBtwDeclinesApprovalsAndRefusesOtherRequests(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, out := btwFeed(p,
		`{"id":77,"method":"item/commandExecution/requestApproval","params":{"threadId":"thr-fork","command":"rm -rf ."}}`,
		`{"id":78,"method":"item/tool/requestUserInput","params":{"threadId":"thr-fork"}}`,
	)
	assert.Empty(t, events, "the fork asks no dialog: nothing is shown and nothing is accepted")
	require.Len(t, out, 2)
	assert.Equal(t, `{"id":77,"result":{"decision":"decline"}}`, out[0])
	assert.Equal(t, -32601, int(message(t, out[1])["error"].(map[string]any)["code"].(float64)))
}

// A failed turn fails with its own message.
func TestBtwFailedTurnFailsWithItsMessage(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p,
		`{"method":"error","params":{"threadId":"thr-fork","willRetry":false,"error":{"message":"fallo simulado"}}}`,
		`{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"failed","error":{"message":"fallo simulado"}}}}`,
	)
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("fallo simulado")}, events)
}

// An interrupted turn is a failed answer, never a done one.
func TestBtwInterruptedTurnFails(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	events, _ := btwFeed(p, `{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"interrupted"}}}`)
	require.Len(t, events, 1)
	assert.Equal(t, models.BtwFailed, events[0].Kind)
}

// A fork of a thread codex no longer has is reported as gone, with no event, so the caller can forget the session.
func TestBtwForkOfAGoneThreadIsGone(t *testing.T) {
	p := newBtwProtocol("/wt", "thr-gone", "hola")
	p.Start()
	btwFeed(p, `{"id":1,"result":{}}`)
	events, _ := btwFeed(p, `{"id":2,"error":{"message":"no rollout found for thread id thr-gone"}}`)
	assert.Empty(t, events)
	assert.True(t, p.Gone())
	assert.True(t, p.Done())
}

// Any other refusal of the fork fails the answer with its message.
func TestBtwForkRefusedFailsWithItsMessage(t *testing.T) {
	p := newBtwProtocol("/wt", "thr-main", "hola")
	p.Start()
	btwFeed(p, `{"id":1,"result":{}}`)
	events, _ := btwFeed(p, `{"id":2,"error":{"message":"sandbox no disponible"}}`)
	require.Len(t, events, 1)
	assert.Equal(t, models.BtwFailed, events[0].Kind)
	assert.Contains(t, events[0].Text, "sandbox no disponible")
	assert.False(t, p.Gone())
}

// A refused handshake fails the answer, and nothing else is sent.
func TestBtwInitializeRefusedFails(t *testing.T) {
	p := newBtwProtocol("/wt", "thr-main", "hola")
	p.Start()
	events, out := btwFeed(p, `{"id":1,"error":{"message":"no arranca"}}`)
	require.Len(t, events, 1)
	assert.Equal(t, models.BtwFailed, events[0].Kind)
	assert.Empty(t, out)
}

// After the answer ends, the lines that follow belong to nothing and are ignored.
func TestBtwLinesAfterTheEndAreIgnored(t *testing.T) {
	p := btwHandshake(t, "thr-fork")
	btwFeed(p, `{"method":"turn/completed","params":{"threadId":"thr-fork","turn":{"id":"t1","status":"completed"}}}`)
	events, out := btwFeed(p, `{"method":"item/agentMessage/delta","params":{"threadId":"thr-fork","delta":"tarde"}}`)
	assert.Empty(t, events)
	assert.Empty(t, out)
}
