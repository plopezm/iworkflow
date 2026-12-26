package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The chat of a bot (S6) is the sidebar language: the conversations are a card with its "+ Nueva" in the head, and the open
// conversation is a card whose head names it and whose body is the transcript. The transcript uses the app's bubbles, the
// same ones the task transcripts use, so a conversation reads the same in both places.

// sectionOf returns the markup of the element that carries marker, from its opening tag to the first closing tag of the given
// name after it.
func sectionOf(t *testing.T, html string, marker string, closing string) string {
	t.Helper()
	at := strings.Index(html, marker)
	require.GreaterOrEqual(t, at, 0, "no element carries %s", marker)
	start := strings.LastIndex(html[:at], "<")
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(html[at:], closing)
	require.GreaterOrEqual(t, end, 0, "%s is not closed after %s", closing, marker)
	return html[start : at+end+len(closing)]
}

func TestChatConversationsAreASidebarCardWithNewInTheHead(t *testing.T) {
	html := renderES(t, Chat(chatView(false)))
	list := sectionOf(t, html, `data-chat-sidebar`, `</aside>`)

	assert.Contains(t, list, `<section class="sidebar-card"`, "the conversations are a card")
	assert.Contains(t, list, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, list, "Conversaciones", "the card is titled Conversaciones")

	newButton := sectionOf(t, list, `data-chat-new`, `</button>`)
	assert.Contains(t, newButton, `<span aria-hidden="true">+ </span>Nueva`, "the button reads + Nueva")
	assert.Contains(t, newButton, `aria-label="Nueva conversación"`, "the accessible name stays the full label")
}

func TestChatConversationIsASidebarCardHeadedByItsTitle(t *testing.T) {
	view := chatView(false)
	view.SessionTitle = "Webhook de pagos"
	html := renderES(t, Chat(view))
	main := sectionOf(t, html, `data-chat-main`, `</section>`)

	assert.Contains(t, main, `class="sidebar-card `, "the open conversation is a card")
	assert.Contains(t, main, `class="sidebar-card-head`, "the card head names the conversation")
	assert.Contains(t, main, "Webhook de pagos", "the head shows the conversation title")
	assert.Contains(t, html, `data-chat-heading`, "the heading keeps its focus hook")
}

func TestChatTranscriptUsesTheAppBubbles(t *testing.T) {
	html := renderES(t, ChatLive(chatView(false)))

	assert.Contains(t, html, `<ol class="transcript`, "the messages form the app's transcript")
	assert.Contains(t, html, `class="msg msg-user"`, "the user's message is a msg bubble")
	assert.Contains(t, html, `class="msg-role">Tú<`, "the user's bubble names its author")
	assert.Contains(t, html, `class="msg msg-assistant"`, "the answer is a msg bubble")
	assert.Contains(t, html, `class="msg-role">Ana<`, "the answer's bubble names the bot")
	assert.Contains(t, html, `<details class="tool`, "a tool output is a tool disclosure")
	assert.Contains(t, html, `tool-output`, "the output sits in the tool's output block")
	assert.Contains(t, html, `data-chat-message="tool"`, "the tool row keeps its hook")
	assert.Contains(t, html, `data-chat-message="user"`, "the user row keeps its hook")
	assert.Contains(t, html, `data-chat-message="assistant"`, "the assistant row keeps its hook")
	assert.Contains(t, html, `data-chat-message="note"`, "the note row keeps its hook")
}

func TestChatToolBubbleSaysItsStatusThroughTheToolClass(t *testing.T) {
	view := chatView(false)
	view.Messages = []state.ChatMessageRow{{Role: state.ChatRoleTool, Tool: "ejecutar_comando", ToolStatus: "error", Text: "exit 1"}}
	html := renderES(t, ChatLive(view))

	assert.Contains(t, html, `class="tool tool-error`, "a failed tool keeps the error mark of the app's tools")
}

func TestChatLogIsNotATranslucentPanel(t *testing.T) {
	html := renderES(t, ChatLive(chatView(true)))
	assert.NotContains(t, html, "bg-surface/50", "no text sits on a see-through panel (S2)")
	assert.NotContains(t, html, "bg-accent/10", "the user's bubble is the app's, not a tint over the page")
}

func TestChatPendingBannerLinksToViewPermissions(t *testing.T) {
	html := renderES(t, Chat(chatView(false)))
	assert.Contains(t, html, "Ver permisos", "the banner offers Ver permisos")
	assert.NotContains(t, html, "Revisar permisos")
}

func TestChatRunningAnswerSaysPensandoAndDetener(t *testing.T) {
	html := renderES(t, ChatLive(chatView(true)))
	running := sectionOf(t, html, `data-chat-running`, `</div>`)

	assert.Contains(t, running, "Pensando…", "a running answer says it is thinking")
	assert.Contains(t, running, "Detener", "a running answer offers Detener")
}
