package codex

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// requestID returns the JSON-RPC id of the first request of out whose method is method.
func requestID(t *testing.T, out []string, method string) string {
	t.Helper()
	for _, line := range out {
		record := message(t, line)
		if record["method"] == method {
			return fmt.Sprint(record["id"])
		}
	}
	require.Failf(t, "no request", "%s not in %v", method, out)
	return ""
}

// noticeTexts returns the text of each notice among events.
func noticeTexts(events []models.AgentEvent) []string {
	var texts []string
	for _, event := range events {
		if notice, ok := event.(models.Notice); ok {
			texts = append(texts, notice.Message)
		}
	}
	return texts
}

// A replacement thread is saved only once codex accepts the first turn on it: a refused turn leaves the saved id alone, so a
// refused prompt cannot overwrite the conversation the user had.
func TestARefusedFirstTurnKeepsTheSavedThread(t *testing.T) {
	saved := "thr-old"
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, func(id string) { threads = append(threads, id) })
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	feed(p, `{"id":2,"error":{"message":"connection reset"}}`)
	feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)

	out := send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, fmt.Sprintf(`{"id":%s,"error":{"message":"turn refused"}}`, requestID(t, out, "turn/start")))

	assert.Empty(t, threads, "a refused turn saves nothing: the saved id stays the one that failed to resume")
}

// The replacement thread is saved when codex accepts its first turn: from then on it is the conversation.
func TestTheReplacementThreadIsSavedWhenItsFirstTurnIsAccepted(t *testing.T) {
	saved := "thr-old"
	var threads []string
	p := newAppServerProtocol(appServerConfig{cwd: "/wt", resumeThread: &saved}, func(id string) { threads = append(threads, id) })
	p.Start()
	feed(p, `{"id":1,"result":{}}`)
	feed(p, `{"id":2,"error":{"message":"connection reset"}}`)
	feed(p, `{"id":3,"result":{"thread":{"id":"thr-new"}}}`)

	out := send(t, p, models.PromptCommand{Message: "hola"})
	feed(p, fmt.Sprintf(`{"id":%s,"result":{"turn":{"id":"t1"}}}`, requestID(t, out, "turn/start")))

	assert.Equal(t, []string{"thr-new"}, threads)
}

// A refused turn ends the agent, and the prompts queued behind it are not sent: the user is told how many to send again.
func TestARefusedTurnSaysHowManyQueuedPromptsWereNotSent(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	first := send(t, p, models.PromptCommand{Message: "uno"})
	send(t, p, models.PromptCommand{Message: "dos"})
	send(t, p, models.PromptCommand{Message: "tres"})

	events, _ := feed(p, fmt.Sprintf(`{"id":%s,"error":{"message":"busy"}}`, requestID(t, first, "turn/start")))

	assert.True(t, p.Ended(), "the refused turn ends the agent")
	assert.Contains(t, noticeTexts(events), "2 mensajes en cola no se enviaron: vuelve a enviarlos al relanzar codex.")
}

// The options of a user question keep their labels, which codex receives as the answer, and show their descriptions in the dialog.
func TestUserInputOptionsShowTheirDescriptions(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")

	events, _ := feed(p, `{"id":"srv-1","method":"item/tool/requestUserInput","params":{"questions":[{"id":"q1","header":"Mode","question":"Pick one","options":[{"label":"Fast","description":"quick answers"},{"label":"Deep","description":"more reasoning"}]}]}}`)

	require.Len(t, events, 1)
	request, ok := events[0].(models.DialogRequested)
	require.True(t, ok, "the question opens a dialog")
	assert.Equal(t, "Mode: Pick one\nFast: quick answers\nDeep: more reasoning", request.Request.Title)
	assert.Equal(t, models.SelectDialog{Options: []string{"Fast", "Deep"}}, request.Request.Kind)
}

// Descriptions that do not fit the listing bound are refused whole, never shown in part.
func TestUserInputOptionsThatDoNotFitAreRefused(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	long := strings.Repeat("x", maxListChars+100)

	events, _ := feed(p, `{"id":"srv-2","method":"item/tool/requestUserInput","params":{"questions":[{"id":"q1","header":"Mode","question":"Pick one","options":[{"label":"Fast","description":"`+long+`"}]}]}}`)

	for _, event := range events {
		_, opened := event.(models.DialogRequested)
		assert.False(t, opened, "a question whose descriptions do not fit opens no dialog")
	}
	assert.Contains(t, strings.Join(noticeTexts(events), "\n"), "no puede mostrar completa")
}
