//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical across runtimes.
package codex

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime"
)

// Protocol constants of `codex app-server` (JSON-RPC over stdio; its messages carry no "jsonrpc" field).
const (
	clientName    = "iworkflow"
	clientVersion = "1"
	// approvalPolicyOnRequest asks the user before codex runs a command or changes a file outside what it may do alone.
	approvalPolicyOnRequest = "on-request"
	// sandboxWorkspaceWrite lets codex write in the task folder, and the related folders through the turn sandbox.
	sandboxWorkspaceWrite = "workspace-write"
	sandboxPolicyWorkType = "workspaceWrite"
	methodNotFound        = -32601
	maxToolTextChars      = 20_000
	maxSummaryChars       = 500
	// maxCommandChars is the longest command an approval shows whole; a longer one is never offered for acceptance.
	maxCommandChars    = 4_000
	decisionAccept     = "accept"
	decisionDecline    = "decline"
	decisionCancel     = "cancel"
	statusFailed       = "failed"
	statusDeclined     = "declined"
	turnStatusFailed   = "failed"
	dialogCommandTitle = "Permiso para ejecutar un comando"
	dialogFileTitle    = "Permiso para modificar archivos"
	defaultFileMessage = "codex quiere modificar archivos del proyecto"
	toolCommand        = "bash"
	toolFileChange     = "edit"
	toolWebSearch      = "web_search"
	toolImageView      = "view_image"
	threadGoneText     = "no rollout found"
)

// appServerConfig is what the thread and its turns are opened with.
type appServerConfig struct {
	// cwd is the working folder of the thread.
	cwd string
	// resumeThread is the thread to reopen with thread/resume; nil starts a new one.
	resumeThread *string
	// model is the model slug of the thread and of every turn; nil uses the default of codex.
	model *string
	// effort is the reasoning effort of every turn (low, medium, high, xhigh, ...); nil uses the default of codex.
	effort *string
	// addDirs are the related project folders the turns may write in, as the turn sandbox writable roots.
	addDirs []string
	// announceNew says the thread is new because the saved one could not be read: the user is told so.
	announceNew bool
}

// appPhase is the stage of the handshake and of the thread.
type appPhase uint8

const (
	phaseStarting appPhase = iota
	phaseReady
	phaseFailed
)

// appRequestKind says which of our own requests is waiting for its reply.
type appRequestKind uint8

const (
	rpcInitialize appRequestKind = iota
	rpcThreadStart
	rpcThreadResume
	rpcTurnStart
	rpcTurnInterrupt
)

// appApproval is a command or file-change approval waiting for the user. rpcID is the request the reply answers.
type appApproval struct {
	rpcID any
}

// appServerProtocol turns the lines of `codex app-server` into domain events and the commands into its requests. It
// runs the handshake (initialize, initialized, thread/start or thread/resume), sends one turn at a time, maps the
// streamed items to events and answers the approvals through the dialogs. It never answers an approval by itself.
type appServerProtocol struct {
	config   appServerConfig
	phase    appPhase
	threadID string
	nextID   uint64
	requests map[uint64]appRequestKind

	outgoing []string
	// queued holds the input of the prompts not sent yet: one turn is in flight at a time.
	queued       [][]any
	turnInFlight bool
	turnID       string
	// abortPending is an abort that arrived while the turn/start had no turn id yet: it interrupts once the id arrives.
	abortPending  bool
	running       bool
	reportedError bool
	// thinking is the reasoning streamed by the running turn. It belongs to that turn: it is dropped when the turn ends.
	thinking  string
	approvals map[string]appApproval
	onThread  func(threadID string)
	// fallbackThread is set when a resume failed for another reason than a missing thread: the thread that replaces it is not
	// saved, so the id that failed stays the saved one and a later resume can still reach it.
	fallbackThread bool
}

var _ runtime.LineCodec = (*appServerProtocol)(nil)

// newAppServerProtocol returns the codec of one app-server process. onThread receives the thread id once it is known, so
// the adapter can keep it for a resume.
func newAppServerProtocol(config appServerConfig, onThread func(threadID string)) *appServerProtocol {
	if onThread == nil {
		onThread = func(string) {}
	}
	return &appServerProtocol{
		config:    config,
		nextID:    1,
		requests:  make(map[uint64]appRequestKind),
		approvals: make(map[string]appApproval),
		onThread:  onThread,
	}
}

// Start begins the handshake: the client sends initialize.
func (p *appServerProtocol) Start() []string {
	p.sendRequest(rpcInitialize, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": clientName, "version": clientVersion},
		"capabilities": map[string]any{"experimentalApi": false},
	})
	return p.TakeOutgoing()
}

// TakeOutgoing returns the lines the codec produced on its own, in order.
func (p *appServerProtocol) TakeOutgoing() []string {
	out := p.outgoing
	p.outgoing = nil
	return out
}

func (p *appServerProtocol) sendRequest(kind appRequestKind, method string, params map[string]any) {
	id := p.nextID
	p.nextID++
	p.requests[id] = kind
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"id": id, "method": method, "params": params}))
}

func (p *appServerProtocol) sendNotification(method string) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"method": method}))
}

func (p *appServerProtocol) reply(id any, result any) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{"id": id, "result": result}))
}

func (p *appServerProtocol) replyError(id any, code int, message string) {
	p.outgoing = append(p.outgoing, encodeLine(map[string]any{
		"id":    id,
		"error": map[string]any{"code": code, "message": message},
	}))
}

// Encode turns a command into a request, or queues a prompt until the thread is ready and the previous turn is over.
func (p *appServerProtocol) Encode(command models.AgentCommand, _ string) (string, bool, error) {
	switch cmd := command.(type) {
	case models.PromptCommand:
		if p.phase == phaseFailed {
			return "", false, werrors.Runtime("el agente de codex no está disponible")
		}
		p.queued = append(p.queued, turnInput(cmd.Message, cmd.Images))
		p.pump()
		return "", false, nil

	case models.AbortCommand:
		// The prompts queued behind the turn are dropped, so none starts after the abort.
		p.queued = nil
		switch {
		case p.turnInFlight && p.turnID != "":
			p.interrupt()
		case p.turnInFlight:
			p.abortPending = true
		}
		return "", false, nil

	case models.AnswerDialogCommand:
		return p.encodeAnswer(cmd)

	default:
		return "", false, werrors.Unsupported(fmt.Sprintf("comando de agente no soportado: %v", command))
	}
}

// turnInput is the input of one turn: the text first, then one image per attachment as a data URL.
func turnInput(message string, images []models.ImageAttachment) []any {
	input := make([]any, 0, 1+len(images))
	if message != "" {
		input = append(input, map[string]any{"type": "text", "text": message})
	}
	for _, img := range images {
		input = append(input, map[string]any{"type": "image", "url": "data:" + img.MimeType + ";base64," + img.Data})
	}
	return input
}

// encodeAnswer answers the approval the dialog asks for. Only an explicit confirmation accepts the request.
func (p *appServerProtocol) encodeAnswer(cmd models.AnswerDialogCommand) (string, bool, error) {
	approval, ok := p.approvals[cmd.DialogID]
	if !ok {
		return "", false, nil
	}
	delete(p.approvals, cmd.DialogID)
	decision := decisionDecline
	switch answer := cmd.Answer.(type) {
	case models.ConfirmedAnswer:
		if answer.Confirmed {
			decision = decisionAccept
		}
	case models.CancelledAnswer:
		decision = decisionCancel
	}
	p.reply(approval.rpcID, map[string]any{"decision": decision})
	return "", false, nil
}

// pump sends the next queued prompt as a turn, when the thread is ready and no turn is in flight.
func (p *appServerProtocol) pump() {
	if p.phase != phaseReady || p.turnInFlight || p.threadID == "" || len(p.queued) == 0 {
		return
	}
	next := p.queued[0]
	p.queued = p.queued[1:]
	p.turnInFlight = true
	params := map[string]any{"threadId": p.threadID, "input": next}
	if p.config.model != nil {
		params["model"] = *p.config.model
	}
	if p.config.effort != nil {
		params["effort"] = *p.config.effort
	}
	if len(p.config.addDirs) > 0 {
		params["sandboxPolicy"] = map[string]any{"type": sandboxPolicyWorkType, "writableRoots": p.config.addDirs}
	}
	p.sendRequest(rpcTurnStart, "turn/start", params)
}

// Decode processes one stdout line of the app-server.
func (p *appServerProtocol) Decode(_ models.TaskID, line string) []models.AgentEvent {
	var record map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &record); err != nil {
		return nil
	}
	method, hasMethod := record["method"].(string)
	id, hasID := record["id"]
	switch {
	case hasMethod && hasID:
		return p.decodeServerRequest(method, id, record)
	case hasMethod:
		return p.decodeNotification(method, record)
	case hasID:
		return p.decodeReply(id, record)
	default:
		return nil
	}
}

// decodeReply handles the answer to one of our requests.
func (p *appServerProtocol) decodeReply(id any, record map[string]any) []models.AgentEvent {
	key, ok := parseID(id)
	if !ok {
		return nil
	}
	kind, known := p.requests[key]
	if !known {
		return nil
	}
	delete(p.requests, key)
	if rawErr, failed := record["error"]; failed {
		return p.replyFailed(kind, errorMessage(rawErr))
	}
	result, _ := record["result"].(map[string]any)
	switch kind {
	case rpcInitialize:
		p.onInitialized()
		return nil
	case rpcThreadStart, rpcThreadResume:
		return p.threadOpened(result)
	case rpcTurnStart:
		p.turnID = turnIDOf(result)
		if p.abortPending && p.turnID != "" {
			p.abortPending = false
			p.interrupt()
		}
		return nil
	default:
		return nil
	}
}

// replyFailed explains a request of ours that the app-server refused. A resume that fails starts a new thread instead.
func (p *appServerProtocol) replyFailed(kind appRequestKind, message string) []models.AgentEvent {
	switch kind {
	case rpcInitialize:
		return p.fail("no se pudo iniciar codex: " + message)
	case rpcThreadStart:
		return p.fail("no se pudo abrir la sesión de codex: " + message)
	case rpcThreadResume:
		p.config.resumeThread = nil
		// A thread codex no longer has is replaced in the saved id; any other refusal keeps the saved id for a later retry.
		p.fallbackThread = !strings.Contains(message, threadGoneText)
		p.sendThreadStart()
		return []models.AgentEvent{models.Notice{Level: models.NoticeWarning, Message: "no se pudo reanudar la sesión de codex: empieza una sesión nueva, sin el historial anterior."}}
	case rpcTurnStart:
		p.turnInFlight = false
		p.turnID = ""
		p.abortPending = false
		p.thinking = ""
		p.pump()
		return []models.AgentEvent{errorEvent("codex no pudo empezar el turno: " + message)}
	default:
		return []models.AgentEvent{errorEvent(message)}
	}
}

// onInitialized completes the handshake: the initialized notification, then the thread to open.
func (p *appServerProtocol) onInitialized() {
	p.sendNotification("initialized")
	if p.config.resumeThread != nil {
		p.sendThreadResume(*p.config.resumeThread)
		return
	}
	p.sendThreadStart()
}

// sendThreadStart opens a new thread in the folder, with the sandbox and approvals of this runtime.
func (p *appServerProtocol) sendThreadStart() {
	params := map[string]any{
		"cwd":            p.config.cwd,
		"approvalPolicy": approvalPolicyOnRequest,
		"sandbox":        sandboxWorkspaceWrite,
		"ephemeral":      false,
	}
	if p.config.model != nil {
		params["model"] = *p.config.model
	}
	p.sendRequest(rpcThreadStart, "thread/start", params)
}

// sendThreadResume reopens the thread the session file of the task names.
func (p *appServerProtocol) sendThreadResume(threadID string) {
	params := map[string]any{
		"threadId":       threadID,
		"cwd":            p.config.cwd,
		"approvalPolicy": approvalPolicyOnRequest,
		"sandbox":        sandboxWorkspaceWrite,
	}
	if p.config.model != nil {
		params["model"] = *p.config.model
	}
	p.sendRequest(rpcThreadResume, "thread/resume", params)
}

// threadOpened records the thread the app-server opened, keeps it for a resume and sends the queued prompts. The thread that
// replaces a refused resume is not kept: the saved id is the one that failed, so the next resume can still try it.
func (p *appServerProtocol) threadOpened(result map[string]any) []models.AgentEvent {
	thread, _ := result["thread"].(map[string]any)
	threadID, _ := thread["id"].(string)
	if threadID == "" {
		return p.fail("codex no devolvió el identificador de la sesión")
	}
	p.threadID = threadID
	p.phase = phaseReady
	if !p.fallbackThread {
		p.onThread(threadID)
	}
	p.pump()
	events := []models.AgentEvent{models.AgentSessionChanged{SessionRef: threadID}}
	if p.config.announceNew {
		p.config.announceNew = false
		notice := models.Notice{Level: models.NoticeWarning, Message: "no hay una conversación guardada de codex para reanudar: empieza una conversación nueva, sin el historial anterior."}
		events = append([]models.AgentEvent{notice}, events...)
	}
	return events
}

// interrupt asks codex to stop the running turn of the thread.
func (p *appServerProtocol) interrupt() {
	p.sendRequest(rpcTurnInterrupt, "turn/interrupt", map[string]any{"threadId": p.threadID, "turnId": p.turnID})
}

// fail ends the codec: no prompt is sent again, and the running turn is settled.
func (p *appServerProtocol) fail(message string) []models.AgentEvent {
	p.phase = phaseFailed
	p.queued = nil
	p.turnInFlight = false
	events := []models.AgentEvent{errorEvent(message)}
	if p.running {
		p.running = false
		events = append(events, models.RunSettled{})
	}
	return events
}

// decodeNotification maps the notifications of the app-server to events.
func (p *appServerProtocol) decodeNotification(method string, record map[string]any) []models.AgentEvent {
	params, _ := record["params"].(map[string]any)
	switch method {
	case "turn/started":
		p.running = true
		p.reportedError = false
		return []models.AgentEvent{models.RunStarted{}}
	case "turn/completed":
		return p.turnCompleted(params)
	case "item/started":
		return p.itemStarted(objectField(params, "item"))
	case "item/completed":
		return p.itemCompleted(objectField(params, "item"))
	case "item/agentMessage/delta":
		return []models.AgentEvent{models.TextDelta{Delta: stringField(params, "delta")}}
	case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		delta := stringField(params, "delta")
		p.thinking += delta
		return []models.AgentEvent{models.ThinkingDelta{Delta: delta}}
	case "item/commandExecution/outputDelta", "item/fileChange/outputDelta":
		return []models.AgentEvent{models.ToolUpdated{CallID: stringField(params, "itemId"), Output: stringField(params, "delta")}}
	case "error":
		return p.turnError(params)
	case "serverRequest/resolved":
		key := idKey(params["requestId"])
		if _, open := p.approvals[key]; !open {
			return nil
		}
		delete(p.approvals, key)
		return []models.AgentEvent{models.DialogResolved{DialogID: key}}
	default:
		return nil
	}
}

// turnCompleted settles the turn and sends the next queued prompt. A failure already shown by an error notification is not
// repeated.
func (p *appServerProtocol) turnCompleted(params map[string]any) []models.AgentEvent {
	turn := objectField(params, "turn")
	var events []models.AgentEvent
	if stringField(turn, "status") == turnStatusFailed && !p.reportedError {
		if message := turnErrorMessage(turn); message != "" {
			events = append(events, errorEvent(message))
		}
	}
	p.turnInFlight = false
	p.turnID = ""
	p.abortPending = false
	p.thinking = ""
	if p.running {
		p.running = false
		events = append(events, models.RunSettled{})
	}
	p.pump()
	return events
}

// turnError reports an error the app-server raised; one that will be retried is not shown as final.
func (p *appServerProtocol) turnError(params map[string]any) []models.AgentEvent {
	willRetry, _ := params["willRetry"].(bool)
	if willRetry {
		return nil
	}
	message := turnErrorMessage(objectField(params, "error"))
	if message == "" {
		return nil
	}
	p.reportedError = true
	return []models.AgentEvent{errorEvent(message)}
}

// itemStarted reports the tool calls that start. Messages and reasoning are reported when they complete.
func (p *appServerProtocol) itemStarted(item map[string]any) []models.AgentEvent {
	id := stringField(item, "id")
	switch stringField(item, "type") {
	case "commandExecution":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: toolCommand, Args: truncate(stringField(item, "command"), maxSummaryChars)}}
	case "fileChange":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: toolFileChange, Args: changedPaths(item)}}
	case "mcpToolCall":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: stringField(item, "server") + "." + stringField(item, "tool"), Args: jsonText(item["arguments"])}}
	case "dynamicToolCall":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: stringField(item, "tool"), Args: jsonText(item["arguments"])}}
	case "webSearch":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: toolWebSearch, Args: stringField(item, "query")}}
	case "imageView":
		return []models.AgentEvent{models.ToolStarted{CallID: id, ToolName: toolImageView, Args: stringField(item, "path")}}
	default:
		return nil
	}
}

// itemCompleted reports what an item produced: the user message, the assistant message (with the reasoning gathered for
// it) and the end of each tool call.
func (p *appServerProtocol) itemCompleted(item map[string]any) []models.AgentEvent {
	id := stringField(item, "id")
	status := stringField(item, "status")
	switch stringField(item, "type") {
	case "userMessage":
		text, images := userContent(item["content"])
		return []models.AgentEvent{models.UserMessage{Text: text, Images: images}}
	case "agentMessage":
		message := models.AssistantMessage{Text: stringField(item, "text")}
		if p.thinking != "" {
			thinking := p.thinking
			message.Thinking = &thinking
			p.thinking = ""
		}
		return []models.AgentEvent{message}
	case "commandExecution":
		return []models.AgentEvent{models.ToolFinished{
			CallID: id, ToolName: toolCommand, Output: truncate(stringField(item, "aggregatedOutput"), maxToolTextChars),
			IsError: status == statusFailed || status == statusDeclined || exitFailed(item),
		}}
	case "fileChange":
		return []models.AgentEvent{models.ToolFinished{
			CallID: id, ToolName: toolFileChange, Output: changedPaths(item),
			IsError: status == statusFailed || status == statusDeclined,
		}}
	case "mcpToolCall":
		return []models.AgentEvent{models.ToolFinished{
			CallID: id, ToolName: stringField(item, "server") + "." + stringField(item, "tool"),
			Output: truncate(mcpResultText(item), maxToolTextChars), IsError: status == statusFailed,
		}}
	case "dynamicToolCall":
		success, known := item["success"].(bool)
		return []models.AgentEvent{models.ToolFinished{CallID: id, ToolName: stringField(item, "tool"), IsError: known && !success}}
	case "webSearch":
		return []models.AgentEvent{models.ToolFinished{CallID: id, ToolName: toolWebSearch}}
	case "imageView":
		return []models.AgentEvent{models.ToolFinished{CallID: id, ToolName: toolImageView}}
	default:
		return nil
	}
}

// decodeServerRequest answers the requests of the app-server. The two approvals open a dialog; every other request is
// refused, because iworkflow does not serve it.
func (p *appServerProtocol) decodeServerRequest(method string, id any, record map[string]any) []models.AgentEvent {
	params, _ := record["params"].(map[string]any)
	switch method {
	case "item/commandExecution/requestApproval":
		command := stringField(params, "command")
		if utf8.RuneCountInString(command) > maxCommandChars {
			// accept would run what the user never saw: the request is declined, and the user is told why.
			p.reply(id, map[string]any{"decision": decisionDecline})
			return []models.AgentEvent{models.Notice{Level: models.NoticeWarning, Message: "codex pidió ejecutar un comando demasiado largo para mostrarlo completo: se rechaza sin ejecutarlo."}}
		}
		return p.openApproval(id, dialogCommandTitle, command)
	case "item/fileChange/requestApproval":
		message := truncate(stringField(params, "reason"), maxSummaryChars)
		if message == "" {
			message = defaultFileMessage
		}
		return p.openApproval(id, dialogFileTitle, message)
	default:
		p.replyError(id, methodNotFound, "iworkflow no atiende la petición "+method)
		return nil
	}
}

// openApproval asks the user through a confirm dialog. The request waits for the answer; nothing is accepted here.
func (p *appServerProtocol) openApproval(id any, title string, message string) []models.AgentEvent {
	key := idKey(id)
	p.approvals[key] = appApproval{rpcID: id}
	kind := models.ConfirmDialog{}
	if message != "" {
		kind.Message = &message
	}
	return []models.AgentEvent{models.DialogRequested{Request: models.DialogRequest{ID: key, Title: title, Kind: kind}}}
}

// The helpers below read the JSON the app-server sends: a missing or mistyped field reads as empty.

func turnIDOf(result map[string]any) string {
	return stringField(objectField(result, "turn"), "id")
}

func turnErrorMessage(turn map[string]any) string {
	return stringField(objectField(turn, "error"), "message")
}

// userContent joins the text of a user message and counts its images.
func userContent(raw any) (string, uint32) {
	items, _ := raw.([]any)
	var parts []string
	var images uint32
	for _, entry := range items {
		item, _ := entry.(map[string]any)
		switch stringField(item, "type") {
		case "text":
			parts = append(parts, stringField(item, "text"))
		case "image", "localImage":
			images++
		}
	}
	return strings.Join(parts, "\n"), images
}

// changedPaths lists the files a file change touches, one per line.
func changedPaths(item map[string]any) string {
	changes, _ := item["changes"].([]any)
	paths := make([]string, 0, len(changes))
	for _, entry := range changes {
		if path := stringField(asObject(entry), "path"); path != "" {
			paths = append(paths, path)
		}
	}
	return truncate(strings.Join(paths, "\n"), maxSummaryChars)
}

// exitFailed reports a command that exited with a non-zero code.
func exitFailed(item map[string]any) bool {
	code, ok := item["exitCode"].(float64)
	return ok && code != 0
}

// mcpResultText is the text of an MCP tool result, or its error message.
func mcpResultText(item map[string]any) string {
	if message := stringField(objectField(item, "error"), "message"); message != "" {
		return message
	}
	return jsonText(item["result"])
}

func jsonText(value any) string {
	if value == nil {
		return ""
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

// errorMessage reads the message of a JSON-RPC error object.
func errorMessage(raw any) string {
	if message := stringField(asObject(raw), "message"); message != "" {
		return message
	}
	return fmt.Sprint(raw)
}

// errorEvent is the event of a failure: a usage limit when the message names one, else an error notice.
func errorEvent(message string) models.AgentEvent {
	if models.LooksLikeUsageLimit(message) {
		return models.UsageLimitReached{Message: message}
	}
	return models.Notice{Level: models.NoticeError, Message: message}
}

// parseID reads the numeric id of one of our requests.
func parseID(v any) (uint64, bool) {
	number, ok := v.(float64)
	if !ok || number < 0 || number != float64(uint64(number)) {
		return 0, false
	}
	return uint64(number), true
}

// idKey is the key a request id is known by: the dialog id of an approval.
func idKey(id any) string {
	switch typed := id.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func asObject(v any) map[string]any {
	object, _ := v.(map[string]any)
	return object
}

func objectField(record map[string]any, key string) map[string]any {
	return asObject(record[key])
}

func stringField(record map[string]any, key string) string {
	text, _ := record[key].(string)
	return text
}

// encodeLine is one JSON message, without its line ending.
func encodeLine(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// truncate cuts text to limit characters and marks the cut.
func truncate(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}
