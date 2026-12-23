package di_test

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// Stopping an answer answers with the log alone, and the status out of band: the composer is not in the response, so a draft
// typed while the stop is on its way is never replaced. The stopping notice is the log's, so it ends with the answer.
func TestChatStopLeavesTheComposerAloneAndTheNoticeEndsWithTheAnswer(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	botID, r := chatSetup(t, holdServer(t, release, "nunca llega").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, "POST", base+"/send", url.Values{"session_id": {""}, "message": {"espera"}})
	sessionID := formValue(t, sent, "session_id")
	require.Eventually(t, func() bool {
		return strings.Contains(liveOf(t, r, base, sessionID), `data-running="true"`)
	}, 5*time.Second, 10*time.Millisecond)

	stopped := serve(t, r, "POST", base+"/"+url.PathEscape(sessionID)+"/stop", nil)

	assert.Contains(t, stopped, "Stopping the answer")
	assert.NotContains(t, stopped, "<textarea", "the stop answer must not replace the composer")
	assert.NotContains(t, stopped, "data-chat-composer", "the stop answer must not replace the composer")
	assert.Contains(t, stopped, `hx-swap-oob="morph"`, "the status travels out of band, morphed")
	assertMorphOnly(t, stopped)

	live := waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "The answer was stopped.")
	assert.NotContains(t, live, "Stopping the answer", "the stopping notice ends when the answer does")
}

// The tab of one conversation, opened directly, shows that conversation: its messages, its answer, and the list marks it open.
func TestChatSessionTabOpensThatConversation(t *testing.T) {
	module, botID, r := chatModule(t, answerServer(t, "respuesta directa").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, "POST", base+"/send", url.Values{"session_id": {""}, "message": {"abrir directo"}})
	sessionID := formValue(t, sent, "session_id")
	waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "respuesta directa")

	var page bytes.Buffer
	require.NoError(t, tabNamed(t, module, "bot-chat-session").Render(context.Background(), dock.Params{"id": botID, "session": sessionID}).Render(context.Background(), &page))
	html := page.String()

	assert.Contains(t, html, "abrir directo", "the conversation's message is shown")
	assert.Contains(t, html, "respuesta directa", "its answer is shown")
	assert.Contains(t, html, `aria-current="page"`, "the list marks the conversation that is open")
	assert.Contains(t, html, `data-chat-session="`+sessionID+`"`)
}

// Deleting a bot whose answer is held ends the answer, and no later step writes the bot's memory file back.
func TestDeleteBotWithAHeldAnswerLeavesNoMemoryFile(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx := context.Background()
	dataDir := t.TempDir()
	module, err := di.NewModule(dbtest.New(t), dataDir, nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, holdServer(t, release, "nunca llega").URL)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- module.Run(runCtx) }()
	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-done)
	})
	require.Eventually(t, module.Chats.Accepting, 5*time.Second, 5*time.Millisecond, "the chat never started")
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, "POST", base+"/send", url.Values{"session_id": {""}, "message": {"espera"}})
	sessionID := formValue(t, sent, "session_id")
	require.Eventually(t, func() bool {
		return strings.Contains(liveOf(t, r, base, sessionID), `data-running="true"`)
	}, 5*time.Second, 10*time.Millisecond)
	memoryFile := filepath.Join(dataDir, "bots", botID+".db")
	_, statErr := os.Stat(memoryFile)
	require.NoError(t, statErr, "the answer has created the bot's memory file")

	require.NoError(t, module.DeleteBot.Execute(ctx, botID))

	assert.False(t, module.Chats.Running(botID, sessionID), "the held answer has ended when the bot is deleted")
	_, statErr = os.Stat(memoryFile)
	assert.ErrorIs(t, statErr, os.ErrNotExist, "no answer writes the deleted bot's memory file back")
}

// tabNamed is the dock route with that name. It fails the test when there is none.
func tabNamed(t *testing.T, module *di.Module, name string) dock.Route {
	t.Helper()
	for _, tab := range module.Tabs() {
		if tab.Name == name {
			return tab
		}
	}
	require.FailNow(t, "no dock route named "+name)
	return dock.Route{}
}
