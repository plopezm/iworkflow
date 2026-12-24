package di_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// holdServer is an OpenAI-compatible provider that answers only when release is closed, or when the request is cancelled. It
// stands for a slow model, so a turn stays in progress while the test sends and stops.
func holdServer(t *testing.T, release <-chan struct{}, text string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": text}}},
		})
	}))
	t.Cleanup(server.Close)
	return server
}

// failingServer answers every request with an error, the way a provider that is down does.
func failingServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"provider overloaded"}}`, http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	return server
}

// chatSetup builds the module with a bot that talks to baseURL, runs it, and returns the routes of the bot's chat.
func chatSetup(t *testing.T, baseURL string) (string, chi.Router) {
	t.Helper()
	_, botID, r := chatModule(t, baseURL)
	return botID, r
}

// chatModule is chatSetup with the module too, for the tabs of the dock.
func chatModule(t *testing.T, baseURL string) (*di.Module, string, chi.Router) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, context.Background(), module, baseURL)
	done := make(chan error, 1)
	go func() { done <- module.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	require.Eventually(t, module.Chats.Accepting, 5*time.Second, 5*time.Millisecond, "the chat never started")
	r := chi.NewRouter()
	module.Routes(r)
	return module, botID, r
}

// formValue reads the value of the input the screen renders with that name.
func formValue(t *testing.T, html string, name string) string {
	t.Helper()
	match := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(html)
	require.NotNil(t, match, "the screen has no field %s", name)
	return match[1]
}

// waitFor fetches the log until it shows want and its turn has ended, and returns it. The answer is recorded a moment before
// the turn is marked as ended, so a reader that stops at the text alone would see a turn still running.
func waitFor(t *testing.T, fetch func() string, want string) string {
	t.Helper()
	var body string
	require.Eventually(t, func() bool {
		body = fetch()
		return strings.Contains(body, want) && strings.Contains(body, `data-running="false"`)
	}, 5*time.Second, 10*time.Millisecond, "the answer never showed %q and ended", want)
	return body
}

// assertMorphOnly fails for a plain swap in a chat screen: every htmx swap of the screen must morph.
func assertMorphOnly(t *testing.T, html string) {
	t.Helper()
	for _, m := range regexp.MustCompile(`hx-swap="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		assert.True(t, strings.HasPrefix(m[1], "morph:") || m[1] == "none", "hx-swap=%q is a plain swap", m[1])
	}
}

// liveOf is the live part of the conversation: the log the page polls.
func liveOf(t *testing.T, r chi.Router, base string, sessionID string) string {
	t.Helper()
	return fetchOK(t, r, base+"/live?session="+url.QueryEscape(sessionID))
}

// fetchOK answers the GET with its body. A status other than 200 is reported by assert, which, unlike require, may be called
// from a polling goroutine (require would stop that goroutine and leave the test waiting).
func fetchOK(t *testing.T, r chi.Router, target string) string {
	t.Helper()
	code, body := call(r, http.MethodGet, target, nil)
	assert.Equal(t, http.StatusOK, code, "GET %s", target)
	return body
}

func TestChatScreenStartsEmptyAndEverySwapMorphs(t *testing.T) {
	botID, r := chatSetup(t, answerServer(t, "hola").URL)

	screen := serve(t, r, http.MethodGet, "/bots/bot/"+botID+"/chat/screen", nil)

	assert.Contains(t, screen, "data-bot-chat")
	assert.Contains(t, screen, "No conversations yet.")
	assert.Contains(t, screen, "Start a conversation")
	assertMorphOnly(t, screen)
}

func TestChatSendAnswersAndTheLiveViewKeepsTheAnswer(t *testing.T) {
	botID, r := chatSetup(t, answerServer(t, "Hola, ¿qué tal?").URL)
	base := "/bots/bot/" + botID + "/chat"

	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"hola"}})
	sessionID := formValue(t, sent, "session_id")
	assert.NotEmpty(t, sessionID, "the answer carries the conversation, so the next message continues it")
	assertMorphOnly(t, sent)

	live := waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "Hola, ¿qué tal?")
	assert.Contains(t, live, `data-running="false"`)
	assert.Contains(t, live, "hola", "the message stays in the conversation")
	listed := serve(t, r, http.MethodGet, base+"/screen?session="+url.QueryEscape(sessionID), nil)
	assert.Contains(t, listed, "Hola, ¿qué tal?", "a reload of the page shows the same answer")
}

func TestChatRefusesASecondMessageWhileAnswerIsInProgressAndKeepsTheDraft(t *testing.T) {
	release := make(chan struct{})
	freeAnswer := sync.OnceFunc(func() { close(release) })
	defer freeAnswer()
	botID, r := chatSetup(t, holdServer(t, release, "respuesta lenta").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"primera"}})
	sessionID := formValue(t, sent, "session_id")

	refused := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {sessionID}, "message": {"segunda"}})

	assert.Contains(t, refused, "A reply is already in progress in this conversation.")
	assert.Contains(t, refused, "segunda", "the refused message stays in the composer")
	assert.NotContains(t, liveOf(t, r, base, sessionID), "segunda", "the refused message is not recorded")
	freeAnswer()
	waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "respuesta lenta")
}

func TestChatStopEndsTheAnswerWithANoteAndNoAnswer(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	botID, r := chatSetup(t, holdServer(t, release, "nunca llega").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"espera"}})
	sessionID := formValue(t, sent, "session_id")
	require.Eventually(t, func() bool {
		return strings.Contains(liveOf(t, r, base, sessionID), `data-running="true"`)
	}, 5*time.Second, 10*time.Millisecond)

	stopped := serve(t, r, http.MethodPost, base+"/"+url.PathEscape(sessionID)+"/stop", nil)
	assert.Contains(t, stopped, "Stopping the answer")

	live := waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "The answer was stopped.")
	assert.Contains(t, live, `data-running="false"`)
	assert.NotContains(t, live, "nunca llega")
}

func TestChatStopWhenNothingRunsSaysSo(t *testing.T) {
	botID, r := chatSetup(t, answerServer(t, "hola").URL)

	body := serve(t, r, http.MethodPost, "/bots/bot/"+botID+"/chat/s-idle/stop", nil)

	assert.Contains(t, body, "There is no answer to stop.")
}

func TestChatEscapesTheAnswerTheModelGave(t *testing.T) {
	botID, r := chatSetup(t, answerServer(t, "<script>alert(1)</script> y <img src=x onerror=alert(2)>").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"<b>hola</b>"}})
	sessionID := formValue(t, sent, "session_id")

	live := waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "alert(1)")

	assert.NotContains(t, live, "<script>")
	assert.NotContains(t, live, "<img src=x")
	assert.NotContains(t, live, "<b>hola</b>", "the user's own text is escaped too")
	assert.Contains(t, live, "&lt;b&gt;hola&lt;/b&gt;")
}

func TestChatShowsAFailedAnswerAndAnEmptyOneAsNotes(t *testing.T) {
	botID, r := chatSetup(t, failingServer(t).URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"uno"}})
	sessionID := formValue(t, sent, "session_id")

	live := waitFor(t, func() string { return liveOf(t, r, base, sessionID) }, "The answer failed:")

	assert.Contains(t, live, "provider overloaded", "the reason of the failure is shown")
	assert.Contains(t, live, `data-running="false"`)
}

func TestChatOfAMissingBotSaysSo(t *testing.T) {
	_, r := chatSetup(t, answerServer(t, "hola").URL)

	body := serve(t, r, http.MethodGet, "/bots/bot/nope/chat/screen", nil)

	assert.Contains(t, body, "This bot was not found.")
}

// The app runs the module from Start until Shutdown. When it stops, an answer in progress is cancelled, Run returns only after
// the answer has recorded that it was interrupted, and the conversation shows that when it is read again.
func TestModuleRunInterruptsAnAnswerInProgressAndReturnsAfterItRecordsIt(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, holdServer(t, release, "nunca llega").URL)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- module.Run(runCtx) }()
	require.Eventually(t, module.Chats.Accepting, 5*time.Second, 5*time.Millisecond, "the chat never started")
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"espera"}})
	sessionID := formValue(t, sent, "session_id")
	require.Eventually(t, func() bool {
		return strings.Contains(liveOf(t, r, base, sessionID), `data-running="true"`)
	}, 5*time.Second, 10*time.Millisecond)

	stop()

	require.NoError(t, <-done, "Run returns once the answer has ended")
	live := liveOf(t, r, base, sessionID)
	assert.Contains(t, live, "The answer was interrupted because iworkflow stopped.")
	assert.Contains(t, live, `data-running="false"`)
	assert.False(t, module.Chats.Running(botID, sessionID), "no answer is left in progress")
}

// The conversation list answers its own poll: while an answer runs it says so, and it stops saying so when the answer ends.
func TestChatConversationListAnswersItsPollWithTheRunningState(t *testing.T) {
	release := make(chan struct{})
	freeAnswer := sync.OnceFunc(func() { close(release) })
	defer freeAnswer()
	botID, r := chatSetup(t, holdServer(t, release, "fin").URL)
	base := "/bots/bot/" + botID + "/chat"
	sent := serve(t, r, http.MethodPost, base+"/send", url.Values{"session_id": {""}, "message": {"lista"}})
	sessionID := formValue(t, sent, "session_id")

	busy := serve(t, r, http.MethodGet, base+"/sessions?session="+url.QueryEscape(sessionID), nil)
	assert.Contains(t, busy, `data-any-running="true"`)
	assert.Contains(t, busy, `data-chat-session="`+sessionID+`"`)
	assertMorphOnly(t, busy)
	freeAnswer()
	require.Eventually(t, func() bool {
		return strings.Contains(fetchOK(t, r, base+"/sessions?session="+url.QueryEscape(sessionID)), `data-any-running="false"`)
	}, 5*time.Second, 10*time.Millisecond, "the list kept saying that an answer runs")
}
