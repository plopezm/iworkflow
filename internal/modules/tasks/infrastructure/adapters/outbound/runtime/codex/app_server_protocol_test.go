package codex

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// feed decodes each line the way the process runtime does (Decode, then TakeOutgoing) and returns the events and the
// lines the codec wrote, in order.
func feed(p *appServerProtocol, lines ...string) ([]models.AgentEvent, []string) {
	var events []models.AgentEvent
	var out []string
	for _, line := range lines {
		events = append(events, p.Decode(models.TaskID{}, line)...)
		out = append(out, p.TakeOutgoing()...)
	}
	return events, out
}

// send encodes a command the way the process runtime does and returns the lines it wrote.
func send(t *testing.T, p *appServerProtocol, command models.AgentCommand) []string {
	t.Helper()
	line, ok, err := p.Encode(command, "")
	require.NoError(t, err)
	var out []string
	if ok {
		out = append(out, line)
	}
	return append(out, p.TakeOutgoing()...)
}

// message parses one line the codec wrote.
func message(t *testing.T, line string) map[string]any {
	t.Helper()
	var record map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &record), line)
	return record
}

// requestNamed returns the params of the first line of out whose method is method, and fails when there is none.
func requestNamed(t *testing.T, out []string, method string) map[string]any {
	t.Helper()
	for _, line := range out {
		record := message(t, line)
		if record["method"] == method {
			params, _ := record["params"].(map[string]any)
			return params
		}
	}
	require.Failf(t, "no request", "%s not in %v", method, out)
	return nil
}

// ready returns a codec whose thread is open: the handshake and thread/start answered with threadID.
func ready(t *testing.T, config appServerConfig, threadID string) (*appServerProtocol, *[]string) {
	t.Helper()
	var threads []string
	p := newAppServerProtocol(config, func(id string) { threads = append(threads, id) })
	p.Start()
	_, out := feed(p, `{"id":1,"result":{"userAgent":"x","codexHome":"/h","platformFamily":"unix","platformOs":"linux"}}`)
	require.NotEmpty(t, out)
	_, _ = feed(p, `{"id":2,"result":{"thread":{"id":"`+threadID+`"}}}`)
	return p, &threads
}

// A new thread is opened in the folder with on-request approvals and the workspace sandbox, after initialize and the
// initialized notification, and its id is reported as the session of the task.
func TestHandshakeOpensANewThreadWithTheSandboxAndApprovals(t *testing.T) {
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt"}, func(id string) { threads = append(threads, id) })

	start := p.Start()
	require.Len(t, start, 1)
	init := message(t, start[0])
	assert.Equal(t, "initialize", init["method"])
	assert.NotContains(t, start[0], `"jsonrpc"`, "codex app-server messages carry no jsonrpc field")
	clientInfo, _ := init["params"].(map[string]any)["clientInfo"].(map[string]any)
	assert.Equal(t, "iworkflow", clientInfo["name"])

	events, out := feed(p, `{"id":1,"result":{}}`)
	assert.Empty(t, events)
	require.Len(t, out, 2)
	assert.Equal(t, `{"method":"initialized"}`, out[0])
	params := requestNamed(t, out, "thread/start")
	assert.Equal(t, "/wt", params["cwd"])
	assert.Equal(t, "on-request", params["approvalPolicy"])
	assert.Equal(t, "workspace-write", params["sandbox"])
	assert.Equal(t, false, params["ephemeral"])
	assert.NotContains(t, params, "model", "no model is sent unless one is chosen")

	events, _ = feed(p, `{"id":2,"result":{"thread":{"id":"thr-1"}}}`)
	assert.Equal(t, []models.AgentEvent{models.AgentSessionChanged{SessionRef: "thr-1"}}, events)
	assert.Equal(t, []string{"thr-1"}, threads)
}

// A saved thread is reopened with thread/resume, and its answer is the session of the task again.
func TestResumeReopensTheSavedThread(t *testing.T) {
	saved := "thr-old"
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, nil)
	p.Start()
	_, out := feed(p, `{"id":1,"result":{}}`)
	params := requestNamed(t, out, "thread/resume")
	assert.Equal(t, "thr-old", params["threadId"])
	assert.Equal(t, `{"method":"initialized"}`, out[0], "the initialized notification comes before the resume")

	events, _ := feed(p, `{"id":2,"result":{"thread":{"id":"thr-old"}}}`)
	assert.Equal(t, []models.AgentEvent{models.AgentSessionChanged{SessionRef: "thr-old"}}, events)
}

// A resume the app-server refuses starts a new thread and tells the user that the history is gone.
func TestAFailedResumeStartsANewThreadWithANotice(t *testing.T) {
	saved := "thr-gone"
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, nil)
	p.Start()
	feed(p, `{"id":1,"result":{}}`)

	events, out := feed(p, `{"id":2,"error":{"message":"no such thread"}}`)
	require.Len(t, events, 1)
	notice, ok := events[0].(models.Notice)
	require.True(t, ok)
	assert.Equal(t, models.NoticeWarning, notice.Level)
	assert.Contains(t, notice.Message, "empieza una sesión nueva")
	assert.Equal(t, "thread/start", message(t, out[0])["method"])

	events, _ = feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)
	assert.Equal(t, []models.AgentEvent{models.AgentSessionChanged{SessionRef: "thr-new"}}, events)
}

// A thread answer with no id fails the agent: a prompt is then refused.
func TestAThreadWithoutIDFailsTheAgent(t *testing.T) {
	p := newAppServerProtocol(appServerConfig{cwd: "/wt"}, nil)
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	events, _ := feed(p, `{"id":2,"result":{"thread":{}}}`)
	require.Len(t, events, 1)
	assert.Equal(t, models.Notice{Level: models.NoticeError, Message: "codex no devolvió el identificador de la sesión"}, events[0])
	_, _, err := p.Encode(models.PromptCommand{Message: "hola"}, "")
	assert.Error(t, err)
}

// An initialize the app-server refuses fails the agent with its message.
func TestInitializeFailureFailsTheAgent(t *testing.T) {
	p := newAppServerProtocol(appServerConfig{cwd: "/wt"}, nil)
	p.Start()
	events, out := feed(p, `{"id":1,"error":{"message":"bad client"}}`)
	assert.Empty(t, out)
	require.Len(t, events, 1)
	assert.Equal(t, models.Notice{Level: models.NoticeError, Message: "no se pudo iniciar codex: bad client"}, events[0])
	_, _, err := p.Encode(models.PromptCommand{Message: "hola"}, "")
	assert.Error(t, err)
}

// A prompt waits for the thread; then it becomes one turn with its text, and the next prompt waits for that turn to end.
func TestPromptsWaitForTheThreadAndGoOneTurnAtATime(t *testing.T) {
	p := newAppServerProtocol(appServerConfig{cwd: "/wt"}, nil)
	p.Start()
	feed(p, `{"id":1,"result":{}}`)

	first := send(t, p, models.PromptCommand{Message: "hola"})
	second := send(t, p, models.PromptCommand{Message: "adiós"})
	assert.Empty(t, first, "no turn before the thread is open")
	assert.Empty(t, second)

	_, out := feed(p, `{"id":2,"result":{"thread":{"id":"thr-1"}}}`)
	turn := requestNamed(t, out, "turn/start")
	assert.Equal(t, "thr-1", turn["threadId"])
	assert.Equal(t, []any{map[string]any{"type": "text", "text": "hola"}}, turn["input"])
	assert.Len(t, out, 1, "one turn at a time: the queued prompt waits")
	assert.Equal(t, "turn/start", message(t, out[len(out)-1])["method"])

	events, _ := feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`, `{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t1","status":"inProgress"}}}`)
	assert.Equal(t, []models.AgentEvent{models.RunStarted{}}, events)

	events, out = feed(p, `{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"t1","status":"completed"}}}`)
	assert.Equal(t, []models.AgentEvent{models.RunSettled{}}, events)
	assert.Equal(t, "adiós", requestNamed(t, out, "turn/start")["input"].([]any)[0].(map[string]any)["text"])
}

// The text of the turn streams as deltas, the reasoning as thinking deltas, and the message completes with its text and
// the reasoning gathered for it.
func TestStreamsTextAndReasoningAndCompletesTheAssistantMessage(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)

	events, _ := feed(p,
		`{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t1"}}}`,
		`{"method":"item/reasoning/textDelta","params":{"delta":"pienso","itemId":"r1","contentIndex":0,"threadId":"thr-1","turnId":"t1"}}`,
		`{"method":"item/agentMessage/delta","params":{"delta":"hola","itemId":"m1","threadId":"thr-1","turnId":"t1"}}`,
		`{"method":"item/completed","params":{"threadId":"thr-1","turnId":"t1","completedAtMs":1,"item":{"type":"agentMessage","id":"m1","text":"hola mundo"}}}`,
	)
	thinking := "pienso"
	assert.Equal(t, []models.AgentEvent{
		models.RunStarted{},
		models.ThinkingDelta{Delta: "pienso"},
		models.TextDelta{Delta: "hola"},
		models.AssistantMessage{Text: "hola mundo", Thinking: &thinking},
	}, events)
}

// Commands run as tool calls: started, updated with their output, and finished, which is an error when the command failed.
func TestToolCallsStartUpdateAndFinish(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)

	events, _ := feed(p,
		`{"method":"item/started","params":{"threadId":"thr-1","turnId":"t1","startedAtMs":1,"item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"/wt","commandActions":[],"status":"inProgress"}}}`,
		`{"method":"item/commandExecution/outputDelta","params":{"delta":"a\n","itemId":"c1","threadId":"thr-1","turnId":"t1"}}`,
		`{"method":"item/completed","params":{"threadId":"thr-1","turnId":"t1","completedAtMs":2,"item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"/wt","commandActions":[],"status":"failed","aggregatedOutput":"boom","exitCode":1}}}`,
	)
	assert.Equal(t, []models.AgentEvent{
		models.ToolStarted{CallID: "c1", ToolName: "bash", Args: "ls"},
		models.ToolUpdated{CallID: "c1", Output: "a\n"},
		models.ToolFinished{CallID: "c1", ToolName: "bash", Output: "boom", IsError: true},
	}, events)
}

// A file change is listed by its paths and finishes as an error only when it failed.
func TestFileChangeListsItsPaths(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)
	events, _ := feed(p,
		`{"method":"item/started","params":{"threadId":"thr-1","turnId":"t1","startedAtMs":1,"item":{"type":"fileChange","id":"f1","changes":[{"path":"a.go"},{"path":"b.go"}],"status":"inProgress"}}}`,
		`{"method":"item/completed","params":{"threadId":"thr-1","turnId":"t1","completedAtMs":2,"item":{"type":"fileChange","id":"f1","changes":[{"path":"a.go"}],"status":"completed"}}}`,
	)
	assert.Equal(t, []models.AgentEvent{
		models.ToolStarted{CallID: "f1", ToolName: "edit", Args: "a.go\nb.go"},
		models.ToolFinished{CallID: "f1", ToolName: "edit", Output: "a.go"},
	}, events)
}

// A command approval opens a confirm dialog and waits: nothing is accepted by itself. The answer is the decision.
func TestCommandApprovalOpensAConfirmDialogAndIsNeverAutoAccepted(t *testing.T) {
	cases := map[string]struct {
		answer   models.DialogAnswer
		decision string
	}{
		"confirmed": {answer: models.ConfirmedAnswer{Confirmed: true}, decision: "accept"},
		"declined":  {answer: models.ConfirmedAnswer{Confirmed: false}, decision: "decline"},
		"cancelled": {answer: models.CancelledAnswer{}, decision: "cancel"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
			events, out := feed(p, `{"id":90,"method":"item/commandExecution/requestApproval","params":{"itemId":"c1","threadId":"thr-1","turnId":"t1","command":"rm -rf x","startedAtMs":1}}`)
			assert.Empty(t, out, "the request waits for the user")
			require.Len(t, events, 1)
			request, ok := events[0].(models.DialogRequested)
			require.True(t, ok)
			assert.Equal(t, "90", request.Request.ID)
			assert.Equal(t, dialogCommandTitle, request.Request.Title)
			confirm, ok := request.Request.Kind.(models.ConfirmDialog)
			require.True(t, ok)
			require.NotNil(t, confirm.Message)
			assert.Equal(t, "rm -rf x", *confirm.Message)

			out = send(t, p, models.AnswerDialogCommand{DialogID: "90", Answer: tc.answer})
			require.Len(t, out, 1)
			reply := message(t, out[0])
			assert.Equal(t, float64(90), reply["id"])
			assert.Equal(t, map[string]any{"decision": tc.decision}, reply["result"])
		})
	}
}

// A file-change approval has its own dialog; without a reason the dialog names the change.
func TestFileChangeApprovalUsesItsOwnDialog(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, _ := feed(p, `{"id":91,"method":"item/fileChange/requestApproval","params":{"itemId":"f1","threadId":"thr-1","turnId":"t1","startedAtMs":1}}`)
	require.Len(t, events, 1)
	request, ok := events[0].(models.DialogRequested)
	require.True(t, ok)
	assert.Equal(t, dialogFileTitle, request.Request.Title)
	assert.Equal(t, defaultFileMessage, *request.Request.Kind.(models.ConfirmDialog).Message)
}

// An answer for a dialog that is not open writes nothing.
func TestAnswerForAnUnknownDialogWritesNothing(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	assert.Empty(t, send(t, p, models.AnswerDialogCommand{DialogID: "nope", Answer: models.ConfirmedAnswer{Confirmed: true}}))
}

// A server request this runtime does not serve is refused with a JSON-RPC error and opens nothing.
func TestUnknownServerRequestsAreRefused(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, `{"id":55,"method":"item/tool/requestUserInput","params":{"threadId":"thr-1"}}`)
	assert.Empty(t, events)
	require.Len(t, out, 1)
	reply := message(t, out[0])
	assert.Equal(t, float64(55), reply["id"])
	assert.Equal(t, map[string]any{"code": float64(methodNotFound), "message": "iworkflow no atiende la petición item/tool/requestUserInput"}, reply["error"])
}

// The server closing a dialog itself resolves it: a later answer writes nothing.
func TestServerRequestResolvedClosesTheDialog(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	feed(p, `{"id":90,"method":"item/commandExecution/requestApproval","params":{"command":"ls","itemId":"c","threadId":"t","turnId":"u","startedAtMs":1}}`)
	events, _ := feed(p, `{"method":"serverRequest/resolved","params":{"requestId":90,"threadId":"thr-1"}}`)
	assert.Equal(t, []models.AgentEvent{models.DialogResolved{DialogID: "90"}}, events)
	assert.Empty(t, send(t, p, models.AnswerDialogCommand{DialogID: "90", Answer: models.ConfirmedAnswer{Confirmed: true}}))
}

// Abort interrupts the running turn by its id; with no turn in flight it writes nothing.
func TestAbortInterruptsTheRunningTurn(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	assert.Empty(t, send(t, p, models.AbortCommand{}), "no turn to interrupt yet")

	send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)
	out := send(t, p, models.AbortCommand{})
	require.Len(t, out, 1)
	params := requestNamed(t, out, "turn/interrupt")
	assert.Equal(t, map[string]any{"threadId": "thr-1", "turnId": "t1"}, params)
}

// The dialog shows the whole command that accept would run: a command that fits is shown in full.
func TestCommandApprovalShowsTheWholeCommand(t *testing.T) {
	command := strings.Repeat("x", maxCommandChars)
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, _ := feed(p, `{"id":90,"method":"item/commandExecution/requestApproval","params":{"itemId":"c1","threadId":"thr-1","turnId":"t1","command":"`+command+`"}}`)
	require.Len(t, events, 1)
	confirm, ok := events[0].(models.DialogRequested).Request.Kind.(models.ConfirmDialog)
	require.True(t, ok)
	require.NotNil(t, confirm.Message)
	assert.Equal(t, command, *confirm.Message)
}

// A command too long to show whole is never offered for acceptance: it is declined, with a notice.
func TestCommandTooLongToShowIsDeclinedWithANotice(t *testing.T) {
	command := strings.Repeat("x", maxCommandChars+1)
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, `{"id":90,"method":"item/commandExecution/requestApproval","params":{"itemId":"c1","threadId":"thr-1","turnId":"t1","command":"`+command+`"}}`)
	assert.Equal(t, []string{`{"id":90,"result":{"decision":"decline"}}`}, out)
	require.Len(t, events, 1)
	notice, ok := events[0].(models.Notice)
	require.True(t, ok, "no dialog may be offered for an unseen command")
	assert.Equal(t, models.NoticeWarning, notice.Level)
}

// Abort while the turn/start is unanswered: the interrupt waits for the turn id and is sent once.
func TestAbortWaitsForTheTurnIDAndInterruptsOnce(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "hola"})
	assert.Empty(t, send(t, p, models.AbortCommand{}), "the turn id is not known yet")

	_, out := feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)
	require.Len(t, out, 1)
	assert.Equal(t, map[string]any{"threadId": "thr-1", "turnId": "t1"}, requestNamed(t, out, "turn/interrupt"))
}

// An abort drops the prompts queued behind the running turn, so none of them starts after the interrupt.
func TestAbortDropsTheQueuedPrompts(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "uno"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)
	assert.Empty(t, send(t, p, models.PromptCommand{Message: "dos"}), "the second prompt waits for the first turn")

	out := send(t, p, models.AbortCommand{})
	require.Len(t, out, 1)
	requireInterrupt := requestNamed(t, out, "turn/interrupt")
	assert.Equal(t, "t1", requireInterrupt["turnId"])

	_, out = feed(p, `{"method":"turn/completed","params":{"turn":{"id":"t1","status":"interrupted"}}}`)
	assert.Empty(t, out, "the queued prompt was dropped: no turn/start follows")
}

// A command the runtime does not declare (steer, follow-up, mode) is refused.
func TestUndeclaredCommandsAreRefused(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	for _, command := range []models.AgentCommand{
		models.SteerCommand{Message: "x"},
		models.FollowUpCommand{Message: "x"},
		models.SetModeCommand{Mode: models.AgentMode("plan")},
	} {
		_, _, err := p.Encode(command, "")
		assert.Error(t, err, "%T", command)
	}
}

// A turn the app-server refuses to start is reported, and the next queued prompt still runs.
func TestTurnStartFailureSettlesOnlyThatPrompt(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	first := send(t, p, models.PromptCommand{Message: "uno"})
	second := send(t, p, models.PromptCommand{Message: "dos"})
	assert.Len(t, first, 1)
	assert.Empty(t, second)

	events, out := feed(p, `{"id":3,"error":{"message":"boom"}}`)
	assert.Equal(t, []models.AgentEvent{models.Notice{Level: models.NoticeError, Message: "codex no pudo empezar el turno: boom"}}, events)
	assert.Equal(t, "dos", requestNamed(t, out, "turn/start")["input"].([]any)[0].(map[string]any)["text"])
}

// A failure the app-server reports once is shown once, even when the turn then fails too.
func TestAnErrorIsShownOnceAndARetryIsNotShown(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`)
	feed(p, `{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t1"}}}`)

	retry, _ := feed(p, `{"method":"error","params":{"error":{"message":"reintentando"},"threadId":"thr-1","turnId":"t1","willRetry":true}}`)
	assert.Empty(t, retry)

	events, _ := feed(p,
		`{"method":"error","params":{"error":{"message":"fallo"},"threadId":"thr-1","turnId":"t1","willRetry":false}}`,
		`{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"t1","status":"failed","error":{"message":"fallo"}}}}`,
	)
	assert.Equal(t, []models.AgentEvent{
		models.Notice{Level: models.NoticeError, Message: "fallo"},
		models.RunSettled{},
	}, events)
}

// A failed turn that no error notification reported shows its own message.
func TestAFailedTurnShowsItsMessageWhenNothingElseDid(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`, `{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t1"}}}`)
	events, _ := feed(p, `{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"t1","status":"failed","error":{"message":"sin cuota"}}}}`)
	assert.Equal(t, []models.AgentEvent{
		models.Notice{Level: models.NoticeError, Message: "sin cuota"},
		models.RunSettled{},
	}, events)
}

// An attached image travels in the turn as a data URL, after the text.
func TestImagesGoAsDataURLs(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	out := send(t, p, models.PromptCommand{Message: "mira", Images: []models.ImageAttachment{{MimeType: "image/png", Data: "AAA"}}})
	assert.Len(t, out, 1)
	input := requestNamed(t, out, "turn/start")["input"].([]any)
	assert.Equal(t, []any{
		map[string]any{"type": "text", "text": "mira"},
		map[string]any{"type": "image", "url": "data:image/png;base64,AAA"},
	}, input)
}

// The model and effort are sent with every turn, and left out when none is chosen.
func TestModelAndEffortAreSentWithEveryTurn(t *testing.T) {
	model, effort := "gpt-x", "high"
	p, _ := ready(t, appServerConfig{cwd: "/wt", model: &model, effort: &effort}, "thr-1")
	params := requestNamed(t, send(t, p, models.PromptCommand{Message: "hola"}), "turn/start")
	assert.Equal(t, "gpt-x", params["model"])
	assert.Equal(t, "high", params["effort"])

	bare, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	bareParams := requestNamed(t, send(t, bare, models.PromptCommand{Message: "hola"}), "turn/start")
	assert.NotContains(t, bareParams, "model")
	assert.NotContains(t, bareParams, "effort")
}

// The related project folders are the writable roots of the turn sandbox.
func TestRelatedFoldersBecomeWritableRoots(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt", addDirs: []string{"/otro"}}, "thr-1")
	params := requestNamed(t, send(t, p, models.PromptCommand{Message: "hola"}), "turn/start")
	assert.Equal(t, map[string]any{"type": "workspaceWrite", "writableRoots": []any{"/otro"}}, params["sandboxPolicy"])
}

// A user message the app-server echoes carries its text and the count of its images.
func TestUserMessageEchoCarriesTextAndImageCount(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, _ := feed(p, `{"method":"item/completed","params":{"threadId":"thr-1","turnId":"t1","completedAtMs":1,"item":{"type":"userMessage","id":"u1","content":[{"type":"text","text":"hola"},{"type":"image","url":"data:image/png;base64,AAA"}]}}}`)
	assert.Equal(t, []models.AgentEvent{models.UserMessage{Text: "hola", Images: 1}}, events)
}

// Lines that are not JSON, and notifications that carry nothing to show, produce no events.
func TestGarbageAndSilentNotificationsAreIgnored(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, "no es json", `{"method":"thread/tokenUsage/updated","params":{}}`, `{"id":999,"result":{}}`)
	assert.Empty(t, events)
	assert.Empty(t, out)
}

// A command that is wrong for its tool call does not break the decoding of the next line.
func TestMalformedToolItemsDoNotPanic(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	lines := []string{
		`{"method":"item/started","params":{"item":{"type":"fileChange","id":"f","changes":["not-an-object"]}}}`,
		`{"method":"item/completed","params":{"item":{"type":"commandExecution","id":"c","exitCode":"x"}}}`,
	}
	for _, line := range lines {
		assert.NotPanics(t, func() { feed(p, line) }, strings.Split(line, ",")[0])
	}
}

// The reasoning belongs to the turn that streamed it: a turn that ends without a message does not leak its reasoning
// into the message of the next turn.
func TestThinkingIsDroppedWhenItsTurnEnds(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "uno"})
	feed(p,
		`{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t1"}}}`,
		`{"method":"item/reasoning/textDelta","params":{"delta":"pienso"}}`,
		`{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"t1","status":"interrupted"}}}`,
	)
	send(t, p, models.PromptCommand{Message: "dos"})
	events, _ := feed(p,
		`{"method":"turn/started","params":{"threadId":"thr-1","turn":{"id":"t2"}}}`,
		`{"method":"item/completed","params":{"item":{"type":"agentMessage","id":"m2","text":"hola"}}}`,
	)
	require.Contains(t, events, models.AgentEvent(models.AssistantMessage{Text: "hola"}), "the second turn carries no thinking of the first")
}

// A resume the app-server refuses starts a new thread, and that thread is not saved over the one that failed to resume:
// the saved id stays, so a later retry can still reach the original conversation.
func TestAFailedResumeDoesNotReplaceTheSavedThread(t *testing.T) {
	saved := "thr-old"
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, func(id string) { threads = append(threads, id) })
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	feed(p, `{"id":2,"error":{"message":"no such thread"}}`)

	events, _ := feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)
	assert.Equal(t, []models.AgentEvent{models.AgentSessionChanged{SessionRef: "thr-new"}}, events, "the new thread is the session of this run")
	assert.Empty(t, threads, "the new thread is not saved over the thread that failed to resume")
}

// A resume refused because the thread is gone (it no longer exists in codex) saves the thread that replaces it, so the
// next start does not retry the missing one forever.
func TestAGoneThreadIsReplacedInTheSavedThread(t *testing.T) {
	saved := "thr-gone"
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, func(id string) { threads = append(threads, id) })
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	feed(p, `{"id":2,"error":{"message":"no rollout found for thread id thr-gone"}}`)

	feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)
	assert.Equal(t, []string{"thr-new"}, threads)
}
