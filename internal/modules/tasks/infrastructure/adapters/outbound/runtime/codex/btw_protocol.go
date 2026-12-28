//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical across runtimes.
package codex

import (
	"encoding/json"
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	// btwNoThreadText is what codex answers when the thread a fork starts from does not exist.
	btwNoThreadText = "no rollout found for thread id"
	// btwEmptyAnswer is the failure of a turn that completed without any text.
	btwEmptyAnswer = "la respuesta llegó vacía"
	// btwInterrupted is the failure of a turn codex interrupted.
	btwInterrupted = "la respuesta se interrumpió"
	// btwTurnFailed is the failure of a turn that failed without a message.
	btwTurnFailed = "el turno falló"
	// approvalDecline answers an approval of the fork: the fork never runs what it asks for.
	approvalDecline = "decline"
	// approvalPolicyUntrusted asks before anything that is not known to be safe; the fork declines every ask.
	approvalPolicyUntrusted = "untrusted"
	// sandboxReadOnly and sandboxPolicyReadOnly are the read-only sandbox of the fork, as thread/fork and turn/start name it.
	sandboxReadOnly       = "read-only"
	sandboxPolicyReadOnly = "readOnly"
)

// btwStage says which request of the fork is waiting for its answer.
type btwStage uint8

const (
	btwStageInit btwStage = iota + 1
	btwStageFork
	btwStageTurn
)

// btwProtocol turns the lines of the fork's `codex app-server` into btw events and the steps of the fork into its
// requests: initialize, thread/fork of the chat thread, then one turn with the question. The fork is ephemeral and
// read-only, its approvals are declined, and the requests it does not serve are refused. It is driven line by line by the
// runner and never writes the chat thread.
type btwProtocol struct {
	cwd        string
	sessionRef string
	question   string
	nextID     uint64
	stages     map[uint64]btwStage
	outgoing   []string
	// forked is the thread of the fork, once codex has created it. Notifications of other threads are not its answer.
	forked string
	// streamed is set once an answer delta arrived; emitted once some text was sent; fallback collects the text of the
	// completed messages, used when no delta came.
	streamed bool
	emitted  bool
	fallback strings.Builder
	// errText is the last error the turn reported (a retried one is not kept).
	errText string
	gone    bool
	done    bool
}

// newBtwProtocol returns the codec of one fork: the chat thread sessionRef is forked in cwd, and question is asked on it.
func newBtwProtocol(cwd string, sessionRef string, question string) *btwProtocol {
	return &btwProtocol{cwd: cwd, sessionRef: sessionRef, question: question, nextID: 1, stages: make(map[uint64]btwStage)}
}

// Start begins the handshake: the fork sends initialize.
func (p *btwProtocol) Start() []string {
	p.sendRequest(btwStageInit, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": clientName, "version": clientVersion},
		"capabilities": map[string]any{"experimentalApi": false},
	})
	return p.TakeOutgoing()
}

// TakeOutgoing returns the lines the codec wrote, in order.
func (p *btwProtocol) TakeOutgoing() []string {
	out := p.outgoing
	p.outgoing = nil
	return out
}

// Done reports whether the fork has ended: its terminal event, or its gone report, was produced.
func (p *btwProtocol) Done() bool {
	return p.done
}

// Gone reports whether codex said the thread the fork starts from does not exist.
func (p *btwProtocol) Gone() bool {
	return p.gone
}

// Streamed reports whether the answer streamed any text before it ended.
func (p *btwProtocol) Streamed() bool {
	return p.streamed
}

func (p *btwProtocol) sendRequest(stage btwStage, method string, params map[string]any) {
	id := p.nextID
	p.nextID++
	p.stages[id] = stage
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"id": id, "method": method, "params": params}))
}

func (p *btwProtocol) sendNotification(method string) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"method": method}))
}

func (p *btwProtocol) reply(id any, result any) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"id": id, "result": result}))
}

func (p *btwProtocol) replyError(id any, code int, message string) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{
		"id":    id,
		"error": map[string]any{"code": code, "message": message},
	}))
}

// Decode processes one stdout line of the fork and returns the events it produces, the terminal one last.
func (p *btwProtocol) Decode(line string) []models.BtwEvent {
	if p.done {
		return nil
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &record); err != nil {
		return nil
	}
	method, hasMethod := record["method"].(string)
	id, hasID := record["id"]
	switch {
	case hasMethod && hasID:
		return p.serverRequest(method, id)
	case hasMethod:
		return p.notification(method, objectField(record, "params"))
	case hasID:
		return p.answer(id, record)
	default:
		return nil
	}
}

// answer handles the reply to one of the fork's requests.
func (p *btwProtocol) answer(id any, record map[string]any) []models.BtwEvent {
	key, ok := parseID(id)
	if !ok {
		return nil
	}
	stage, known := p.stages[key]
	if !known {
		return nil
	}
	delete(p.stages, key)
	if rawErr, failed := record["error"]; failed {
		return p.refused(stage, errorMessage(rawErr))
	}
	result := objectField(record, "result")
	switch stage {
	case btwStageInit:
		p.sendNotification("initialized")
		p.sendRequest(btwStageFork, "thread/fork", map[string]any{
			"threadId":       p.sessionRef,
			"cwd":            p.cwd,
			"ephemeral":      true,
			"excludeTurns":   true,
			"approvalPolicy": approvalPolicyUntrusted,
			"sandbox":        sandboxReadOnly,
		})
		return nil
	case btwStageFork:
		p.forked = stringField(objectField(result, "thread"), "id")
		if p.forked == "" {
			return p.finish(models.NewBtwFailed("codex no devolvió el identificador del fork"))
		}
		p.sendRequest(btwStageTurn, "turn/start", map[string]any{
			"threadId":       p.forked,
			"input":          []any{map[string]any{"type": "text", "text": p.question}},
			"approvalPolicy": approvalPolicyUntrusted,
			"sandboxPolicy":  map[string]any{"type": sandboxPolicyReadOnly},
		})
		return nil
	default:
		return nil
	}
}

// refused explains a request of the fork that codex refused. A fork of a thread codex does not have is gone, not failed.
func (p *btwProtocol) refused(stage btwStage, message string) []models.BtwEvent {
	switch stage {
	case btwStageInit:
		return p.finish(models.NewBtwFailed("no se pudo iniciar codex: " + message))
	case btwStageFork:
		if strings.Contains(message, btwNoThreadText) {
			p.gone = true
			p.done = true
			return nil
		}
		return p.finish(models.NewBtwFailed("no se pudo abrir el fork de la sesión: " + message))
	default:
		return p.finish(models.NewBtwFailed("codex no pudo responder: " + message))
	}
}

// serverRequest answers a request codex sends to the fork. An approval is declined; anything else is refused.
func (p *btwProtocol) serverRequest(method string, id any) []models.BtwEvent {
	if strings.HasSuffix(method, "/requestApproval") {
		p.reply(id, map[string]any{"decision": approvalDecline})
		return nil
	}
	p.replyError(id, methodNotFound, "iworkflow no atiende la petición "+method)
	return nil
}

// notification maps the notifications of the fork to events; those of another thread are not its answer.
func (p *btwProtocol) notification(method string, params map[string]any) []models.BtwEvent {
	if p.forked != "" {
		if thread := stringField(params, "threadId"); thread != "" && thread != p.forked {
			return nil
		}
	}
	switch method {
	case "item/agentMessage/delta":
		delta := stringField(params, "delta")
		if delta == "" {
			return nil
		}
		p.streamed = true
		p.emitted = true
		return []models.BtwEvent{models.NewBtwDelta(delta)}
	case "item/completed":
		item := objectField(params, "item")
		if stringField(item, "type") == "agentMessage" {
			p.fallback.WriteString(stringField(item, "text"))
		}
		return nil
	case "error":
		if willRetry, _ := params["willRetry"].(bool); !willRetry {
			p.errText = errorMessage(objectField(params, "error"))
		}
		return nil
	case "turn/completed":
		return p.turnCompleted(objectField(params, "turn"))
	default:
		return nil
	}
}

// turnCompleted ends the answer by the status of its turn.
func (p *btwProtocol) turnCompleted(turn map[string]any) []models.BtwEvent {
	switch stringField(turn, "status") {
	case "completed":
		var events []models.BtwEvent
		if !p.streamed && p.fallback.Len() > 0 {
			events = append(events, models.NewBtwDelta(p.fallback.String()))
			p.emitted = true
		}
		if !p.emitted {
			return p.finish(models.NewBtwFailed(btwEmptyAnswer))
		}
		return append(events, p.finishEvent(models.NewBtwDone(0)))
	case "failed":
		message := turnErrorMessage(turn)
		if message == "" {
			message = p.errText
		}
		if message == "" {
			message = btwTurnFailed
		}
		return p.finish(models.NewBtwFailed(message))
	default:
		return p.finish(models.NewBtwFailed(btwInterrupted))
	}
}

// finish ends the fork with its terminal event.
func (p *btwProtocol) finish(event models.BtwEvent) []models.BtwEvent {
	return []models.BtwEvent{p.finishEvent(event)}
}

// finishEvent marks the fork done and returns its terminal event.
func (p *btwProtocol) finishEvent(event models.BtwEvent) models.BtwEvent {
	p.done = true
	return event
}
