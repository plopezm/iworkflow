package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// chatView is a conversation with one question, its answer, a tool output and a note.
func chatView(running bool) state.ChatScreen {
	return state.ChatScreen{
		BotID:     "bot-a",
		BotName:   "Ana",
		SessionID: "sess-1",
		Running:   running,
		Sessions: []state.ChatSessionRow{
			{ID: "sess-1", Title: "Primera", Active: true},
			{ID: "sess-2", Title: "Segunda", Running: true},
		},
		Messages: []state.ChatMessageRow{
			{Role: state.ChatRoleUser, Text: "<b>hola</b>"},
			{Role: state.ChatRoleTool, Tool: "read", ToolStatus: "ok", Text: "contenido de la nota"},
			{Role: state.ChatRoleAssistant, Text: "Hola **Ana**, <script>alert(1)</script>"},
			{Role: state.ChatRoleNote, NoteCode: "failed", Text: "provider down"},
		},
		Pending: 2,
	}
}

// The chat is refreshed by morphing only: the screen, its links and its forms, and the live log that polls.
func TestChatScreenSwapsOnlyMorph(t *testing.T) {
	html := renderComponent(t, Chat(chatView(true)))

	assertMorphSwaps(t, html)
	assert.Contains(t, html, `hx-post="/bots/bot/bot-a/chat/send"`)
	assert.Contains(t, html, `hx-target="#bot-chat-bot-a"`)
}

func TestChatLiveLogMorphsItselfAndPollsOnlyWhileAnAnswerRuns(t *testing.T) {
	running := renderComponent(t, ChatLive(chatView(true)))
	idle := renderComponent(t, ChatLive(chatView(false)))

	assertMorphSwaps(t, running)
	assert.Contains(t, running, `hx-get="/bots/bot/bot-a/chat/live?session=sess-1"`)
	assert.Contains(t, running, `hx-swap="morph:outerHTML"`, "the log keeps its element and its scroll, and takes the new state")
	assert.Contains(t, running, `data-running="true"`)
	assert.Contains(t, running, "every 2s [")
	assert.Contains(t, idle, `data-running="false"`)
	assert.Contains(t, running, "Stop", "a running answer can be stopped from the log")
	assert.NotContains(t, idle, "/stop\"", "an idle conversation offers no stop")
}

func TestChatMessagesEscapeTheUserAndTheModelButRenderAnswersAsMarkdown(t *testing.T) {
	html := renderComponent(t, ChatLive(chatView(false)))

	assert.Contains(t, html, "&lt;b&gt;hola&lt;/b&gt;", "the user's text is escaped")
	assert.NotContains(t, html, "<script>alert", "the model's markup never reaches the page")
	assert.NotContains(t, html, "<b>hola</b>")
	assert.Contains(t, html, "Ana", "the answer is shown, with its markdown rendered by the sanitizing renderer")
}

func TestChatToolRowNamesTheToolAndItsStatus(t *testing.T) {
	html := renderComponent(t, ChatLive(chatView(false)))

	assert.Contains(t, html, "read")
	assert.Contains(t, html, "contenido de la nota", "the output is kept behind a disclosure")
}

// A permission request can appear while an answer runs, and the log is the only part that refreshes then: the notice travels
// with the log, so the poll shows it.
func TestChatPendingNoticeTravelsWithTheLogSoThePollShowsIt(t *testing.T) {
	log := renderComponent(t, ChatLive(chatView(true)))

	assert.Contains(t, log, `data-chat-pending`, "the poll answers with the log alone, so the notice must be part of it")
	assert.Contains(t, log, `href="/bots/permissions"`)
}

func TestChatPendingPermissionsLinkToThePermissionsScreenAndAreNotResolvedHere(t *testing.T) {
	html := renderComponent(t, Chat(chatView(false)))

	assert.Contains(t, html, `href="/bots/permissions"`)
	assert.NotContains(t, html, "/permissions/", "the chat offers no decision on a permission request")
}

func TestChatSessionLinksAreStableAndMarkTheOpenOne(t *testing.T) {
	html := renderComponent(t, Chat(chatView(false)))

	assert.Contains(t, html, `aria-current="page"`)
	assert.Contains(t, html, `hx-get="/bots/bot/bot-a/chat/screen?session=sess-2"`)
	assertDistinctStableIDs(t, func(key string) string {
		view := chatView(false)
		view.Sessions = []state.ChatSessionRow{{ID: key, Title: key}}
		return renderComponent(t, Chat(view))
	}, "sess-1", "sess-2", `data-chat-session="`)
}

func TestChatComposerIsLabelledAndSendsWithEnter(t *testing.T) {
	html := renderComponent(t, Chat(chatView(false)))

	assert.Contains(t, html, `aria-label="Message to the bot"`)
	assert.Contains(t, html, `data-chat-input`)
	assert.Contains(t, html, `data-chat-composer`)
	assert.Contains(t, html, `name="session_id" value="sess-1"`)
	assert.Contains(t, html, "Enter sends")
}

func TestChatShowsTheDraftWhenASendIsRefused(t *testing.T) {
	view := chatView(true)
	view.Draft = "lo que escribí"
	view.Problem = state.ProblemTurnInProgress

	html := renderComponent(t, Chat(view))

	assert.Contains(t, html, "lo que escribí")
	assert.Contains(t, html, "A reply is already in progress in this conversation.")
	assert.True(t, strings.Contains(html, `role="status"`), "the outcome is announced in the status place")
}

func TestChatEmptyConversationSaysHowToStart(t *testing.T) {
	view := state.ChatScreen{BotID: "bot-a", BotName: "Ana"}

	html := renderComponent(t, Chat(view))
	require.NotEmpty(t, html)
	assert.Contains(t, html, "Start a conversation with this bot.")
	assert.Contains(t, html, "No conversations yet.")
}

// The list of conversations refreshes itself while an answer runs in any of them, so a "running" badge never outlives its
// answer: the page polls the list alone, and the list says whether a poll is still needed.
func TestChatConversationListPollsWhileAnyAnswerRunsAndSaysSo(t *testing.T) {
	running := chatView(false)
	running.Sessions[1].Running = true
	busy := renderComponent(t, ChatSessions(running))
	assertMorphSwaps(t, busy)
	assert.Contains(t, busy, `data-any-running="true"`)
	assert.Contains(t, busy, `hx-get="/bots/bot/bot-a/chat/sessions?session=sess-1"`)
	assert.Contains(t, busy, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, busy, "every 2s [")

	idle := chatView(false)
	idle.Sessions[1].Running = false
	assert.Contains(t, renderComponent(t, ChatSessions(idle)), `data-any-running="false"`)
}

// A bot's answer never makes the browser load a resource: an image in it is a link the reader may follow, not an image element
// that fetches its address (and the data in its query) as soon as the message is shown.
func TestChatAnswerNeverLoadsARemoteImage(t *testing.T) {
	view := chatView(false)
	view.Messages = []state.ChatMessageRow{{Role: state.ChatRoleAssistant, Text: "Mira ![x](http://host/?q=secret)"}}

	html := renderComponent(t, ChatLive(view))

	assert.NotContains(t, html, "<img", "the answer must not render an image element")
	assert.Contains(t, html, `href="http://host/?q=secret"`)
}
