package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// startFileChange sends the item/started of a file change with the given changes JSON, as codex does before it asks.
func startFileChange(t *testing.T, p *appServerProtocol, itemID string, changes string) {
	t.Helper()
	feed(p, fmt.Sprintf(`{"method":"item/started","params":{"threadId":"thr-1","turnId":"t1","startedAtMs":1,"item":{"type":"fileChange","id":%q,"status":"inProgress","changes":%s}}}`, itemID, changes))
}

// manyChanges is the changes JSON of n files, one add each.
func manyChanges(n int) string {
	entries := make([]string, 0, n)
	for i := range n {
		entries = append(entries, fmt.Sprintf(`{"path":"f%02d.txt","kind":{"type":"add"},"diff":""}`, i))
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// The file-change dialog lists every file the change writes, with its kind, and the write root codex asks for.
func TestFileChangeApprovalListsTheFilesAndTheRoot(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	startFileChange(t, p, "f1", `[{"path":"a.go","kind":{"type":"add"},"diff":""},{"path":"b.go","kind":{"type":"update","move_path":"c.go"},"diff":""}]`)

	events, out := feed(p, `{"id":91,"method":"item/fileChange/requestApproval","params":{"itemId":"f1","threadId":"thr-1","turnId":"t1","startedAtMs":1,"reason":"quiere escribir","grantRoot":"/wt/sub"}}`)
	assert.Empty(t, out, "the request waits for the user")
	require.Len(t, events, 1)
	shown := *events[0].(models.DialogRequested).Request.Kind.(models.ConfirmDialog).Message
	assert.Contains(t, shown, "quiere escribir")
	assert.Contains(t, shown, "a.go")
	assert.Contains(t, shown, "b.go → c.go")
	assert.Contains(t, shown, "/wt/sub")
}

// A file change whose files the codec never saw is declined: nothing is approved that is not shown.
func TestFileChangeApprovalWithoutItsFilesIsDeclined(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, `{"id":91,"method":"item/fileChange/requestApproval","params":{"itemId":"f9","threadId":"thr-1","turnId":"t1","startedAtMs":1}}`)
	require.Len(t, events, 1)
	notice, ok := events[0].(models.Notice)
	require.True(t, ok)
	assert.Equal(t, models.NoticeWarning, notice.Level)
	assert.Contains(t, notice.Message, "se rechaza")
	require.Len(t, out, 1)
	assert.Equal(t, map[string]any{"decision": "decline"}, message(t, out[0])["result"])
}

// A change with more files than the dialog lists whole is declined, not shown in part.
func TestFileChangeApprovalWithTooManyFilesIsDeclined(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	startFileChange(t, p, "f1", manyChanges(31))
	events, out := feed(p, `{"id":91,"method":"item/fileChange/requestApproval","params":{"itemId":"f1","threadId":"thr-1","turnId":"t1","startedAtMs":1}}`)
	require.Len(t, events, 1)
	_, isNotice := events[0].(models.Notice)
	assert.True(t, isNotice, "no dialog opens for a change that cannot be shown whole")
	require.Len(t, out, 1)
	assert.Equal(t, map[string]any{"decision": "decline"}, message(t, out[0])["result"])
}

// A permission request opens a dialog that names what it asks for; accept grants exactly the profile shown, for the
// turn, and any other answer grants nothing.
func TestPermissionRequestOpensADialogAndGrantsOnlyWhatItShowed(t *testing.T) {
	const request = `{"id":92,"method":"item/permissions/requestApproval","params":{"cwd":"/wt","itemId":"p1","threadId":"thr-1","turnId":"t1","startedAtMs":1,"reason":"necesita escribir fuera","permissions":{"fileSystem":{"entries":[{"access":"write","path":{"type":"path","path":"/otra"}},{"access":"read","path":{"type":"glob_pattern","pattern":"/x/**"}}]},"network":{"enabled":true}}}}`
	var requested map[string]any
	require.NoError(t, json.Unmarshal([]byte(request), &requested))
	wanted := requested["params"].(map[string]any)["permissions"]

	cases := map[string]struct {
		answer      models.DialogAnswer
		permissions any
	}{
		"confirmed": {answer: models.ConfirmedAnswer{Confirmed: true}, permissions: wanted},
		"declined":  {answer: models.ConfirmedAnswer{Confirmed: false}, permissions: map[string]any{}},
		"cancelled": {answer: models.CancelledAnswer{}, permissions: map[string]any{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
			events, out := feed(p, request)
			assert.Empty(t, out)
			require.Len(t, events, 1)
			opened, ok := events[0].(models.DialogRequested)
			require.True(t, ok)
			assert.Equal(t, "Permiso adicional de codex", opened.Request.Title)
			shown := *opened.Request.Kind.(models.ConfirmDialog).Message
			assert.Contains(t, shown, "necesita escribir fuera")
			assert.Contains(t, shown, "write /otra")
			assert.Contains(t, shown, "read /x/**")
			assert.Contains(t, shown, "red: permitida")

			out = send(t, p, models.AnswerDialogCommand{DialogID: "92", Answer: tc.answer})
			require.Len(t, out, 1)
			reply := message(t, out[0])
			assert.Equal(t, float64(92), reply["id"])
			assert.Equal(t, map[string]any{"permissions": tc.permissions, "scope": "turn"}, reply["result"])
		})
	}
}

// A permission profile with a field the dialog cannot show whole is declined with a notice.
func TestPermissionRequestWithAFieldItCannotShowIsDeclined(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, `{"id":92,"method":"item/permissions/requestApproval","params":{"cwd":"/wt","itemId":"p1","threadId":"thr-1","turnId":"t1","startedAtMs":1,"permissions":{"fileSystem":{"globScanMaxDepth":3,"entries":[]}}}}`)
	require.Len(t, events, 1)
	notice, ok := events[0].(models.Notice)
	require.True(t, ok)
	assert.Contains(t, notice.Message, "se rechaza")
	require.Len(t, out, 1)
	assert.Equal(t, map[string]any{"permissions": map[string]any{}, "scope": "turn"}, message(t, out[0])["result"])
}

// A user input question with options opens a select dialog whose choice is the answer codex receives.
func TestUserInputWithOptionsOpensASelectDialog(t *testing.T) {
	const request = `{"id":93,"method":"item/tool/requestUserInput","params":{"isBlocking":true,"itemId":"u1","threadId":"thr-1","turnId":"t1","questions":[{"header":"Rama","id":"q1","question":"¿Qué rama?","options":[{"label":"main","description":"principal"},{"label":"dev","description":"desarrollo"}]}]}}`
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, out := feed(p, request)
	assert.Empty(t, out)
	require.Len(t, events, 1)
	opened := events[0].(models.DialogRequested).Request
	assert.Equal(t, "93", opened.ID)
	assert.Contains(t, opened.Title, "¿Qué rama?")
	assert.Equal(t, models.SelectDialog{Options: []string{"main", "dev"}}, opened.Kind)

	out = send(t, p, models.AnswerDialogCommand{DialogID: "93", Answer: models.ValueAnswer{Value: "dev"}})
	require.Len(t, out, 1)
	assert.Equal(t, map[string]any{"answers": map[string]any{"q1": map[string]any{"answers": []any{"dev"}}}}, message(t, out[0])["result"])
}

// A free text question opens an input dialog, and a cancelled one is answered with an error, never with an empty answer.
func TestUserInputFreeTextOpensAnInputDialogAndCancelIsAnError(t *testing.T) {
	const request = `{"id":94,"method":"item/tool/requestUserInput","params":{"isBlocking":true,"itemId":"u2","threadId":"thr-1","turnId":"t1","questions":[{"header":"Nombre","id":"q1","question":"¿Cómo se llama?"}]}}`
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	events, _ := feed(p, request)
	require.Len(t, events, 1)
	_, isInput := events[0].(models.DialogRequested).Request.Kind.(models.InputDialog)
	assert.True(t, isInput)

	out := send(t, p, models.AnswerDialogCommand{DialogID: "94", Answer: models.CancelledAnswer{}})
	require.Len(t, out, 1)
	assert.Contains(t, message(t, out[0]), "error")
	assert.NotContains(t, message(t, out[0]), "result")
}

// A user input request the codec cannot show whole (several questions, a secret, or none) is refused with a notice.
func TestUserInputItCannotShowIsRefusedWithANotice(t *testing.T) {
	cases := map[string]string{
		"several questions": `{"questions":[{"header":"a","id":"q1","question":"uno"},{"header":"b","id":"q2","question":"dos"}]}`,
		"secret":            `{"questions":[{"header":"a","id":"q1","question":"clave","isSecret":true}]}`,
		"no questions":      `{"questions":[]}`,
	}
	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
			events, out := feed(p, `{"id":95,"method":"item/tool/requestUserInput","params":{"threadId":"thr-1","turnId":"t1","itemId":"u3","isBlocking":true,`+params[1:]+`}`)
			require.Len(t, events, 1)
			notice, ok := events[0].(models.Notice)
			require.True(t, ok)
			assert.Equal(t, models.NoticeWarning, notice.Level)
			require.Len(t, out, 1)
			assert.Equal(t, float64(methodNotFound), message(t, out[0])["error"].(map[string]any)["code"])
		})
	}
}

// A thread the app-server cannot read is replaced at the first prompt: the saved id is the replacement once codex accepts the
// user's first turn on it, so a later start reaches the conversation the user is in, and a refused turn saves nothing.
func TestAFailedResumeSavesTheReplacementWhenItsFirstTurnIsAccepted(t *testing.T) {
	saved := "thr-unreadable"
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, func(id string) { threads = append(threads, id) })
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	feed(p, `{"id":2,"error":{"message":"permission denied reading the rollout"}}`)
	feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)
	assert.Empty(t, threads, "nothing is saved before the user writes")

	out := send(t, p, models.PromptCommand{Message: "hola"})
	require.NotEmpty(t, out)
	assert.Empty(t, threads, "the turn is only asked for: nothing is saved before codex accepts it")

	feed(p, `{"id":`+requestID(t, out, "turn/start")+`,"result":{"turn":{"id":"t1"}}}`)
	assert.Equal(t, []string{"thr-new"}, threads)
}

// A turn/start the app-server refuses ends the agent: the codec refuses further prompts, and the runtime ends the process.
func TestTurnStartRefusalEndsTheAgent(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "uno"})
	events, _ := feed(p, `{"id":3,"error":{"message":"boom"}}`)
	assert.Equal(t, []models.AgentEvent{models.Notice{Level: models.NoticeError, Message: "codex no pudo empezar el turno: boom"}}, events)
	assert.True(t, p.Ended())
	_, _, err := p.Encode(models.PromptCommand{Message: "dos"}, "")
	assert.Error(t, err)
}

// A failed initialize or thread start ends the agent too.
func TestFailedHandshakeEndsTheAgent(t *testing.T) {
	p := newAppServerProtocol(appServerConfig{cwd: "/wt"}, nil)
	p.Start()
	feed(p, `{"id":1,"error":{"message":"bad client"}}`)
	assert.True(t, p.Ended())

	q := newAppServerProtocol(appServerConfig{cwd: "/wt"}, nil)
	q.Start()
	feed(q, `{"id":1,"result":{}}`)
	feed(q, `{"id":2,"error":{"message":"no thread"}}`)
	assert.True(t, q.Ended())
}
