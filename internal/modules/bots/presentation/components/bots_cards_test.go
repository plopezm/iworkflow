package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// A bot of the list is a card (S4): its name and state in the head, then the first line of its system prompt, its model and
// its directory, and the two ways in, the chat and the settings tab. The card keeps the id the list refreshes replace.

// botCard returns the markup of one bot's card in the list.
func botCard(t *testing.T, html string, id string) string {
	t.Helper()
	at := strings.Index(html, `id="`+domID("bot-row", id)+`"`)
	require.GreaterOrEqual(t, at, 0, "the list has no card for %s", id)
	end := strings.Index(html[at:], "</article>")
	require.GreaterOrEqual(t, end, 0, "the card of %s is not closed", id)
	return html[at : at+end]
}

// buttonWith returns the markup of the button whose hx-get is the given path.
func buttonWith(t *testing.T, html string, path string) string {
	t.Helper()
	at := strings.Index(html, `hx-get="`+path+`"`)
	require.GreaterOrEqual(t, at, 0, "no element loads %s", path)
	start := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], "</button>")
	require.GreaterOrEqual(t, end, 0, "the button of %s is not closed", path)
	return html[start : at+end+len("</button>")]
}

func TestBotCardIsASidebarCardWithItsNameStateAndFirstPromptLine(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{
		ID:           "atlas",
		Name:         "Atlas",
		SystemPrompt: "Eres Atlas, el bot de pagos.\nRevisa webhooks.",
		ChatProvider: "Anthropic",
		ChatModel:    "claude",
		Workdir:      "/srv/atlas",
	}}}))
	card := botCard(t, html, "atlas")

	assert.Contains(t, card, `class="sidebar-card `, "a bot is a card in the sidebar language")
	assert.Contains(t, card, `class="sidebar-card-head`, "the card has a head with the name and the state")
	assert.Contains(t, card, "Atlas")
	assert.Contains(t, card, "Activo", "an active bot shows its state")
	assert.Contains(t, card, "Eres Atlas, el bot de pagos.", "the card shows the first line of the prompt")
	assert.NotContains(t, card, "Revisa webhooks.", "only the first line of the prompt is on the card")
	assert.Contains(t, card, "Anthropic · claude", "the card names the model")
	assert.Contains(t, card, "/srv/atlas", "the card names the directory")
}

// The name still opens the bot in the dock, as the list always let it (S9: no action is lost with the redesign).
func TestBotCardNameStillOpensTheBotInTheDock(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "atlas", Name: "Atlas"}}}))
	card := botCard(t, html, "atlas")
	assert.Contains(t, card, `href="/bots/bot/atlas"`, "the name links to the bot")
	assert.Contains(t, card, `data-dock-link`, "the link opens the bot in the dock")
	assert.Contains(t, card, ">Atlas</a>", "the link is the bot's name")
}

func TestBotCardShowsPausedWhenTheBotIsPaused(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "atlas", Name: "Atlas", Paused: true}}}))
	assert.Contains(t, botCard(t, html, "atlas"), "Pausado")
}

func TestBotCardWithoutPromptSaysSo(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "atlas", Name: "Atlas", SystemPrompt: "  \n\t\n"}}}))
	assert.Contains(t, botCard(t, html, "atlas"), "Sin prompt de sistema.")
}

func TestBotCardOffersChatAndConfigureAsMorphingTabs(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "atlas", Name: "Atlas"}}}))
	card := botCard(t, html, "atlas")
	assertMorphSwaps(t, card)

	chat := buttonWith(t, card, state.BotTabURL("atlas", state.BotTabChat))
	assert.Contains(t, chat, ">Chat</button>", "the card opens the chat of the bot")

	settings := buttonWith(t, card, state.BotTabURL("atlas", state.BotTabSettings))
	assert.Contains(t, settings, ">Configurar</button>", "Configurar opens the settings tab of the bot")

	for _, button := range []string{chat, settings} {
		assert.Contains(t, button, `hx-target="closest [data-bots-shell]"`, "the tab answers the shell it belongs to")
		assert.Contains(t, button, `hx-swap="morph:outerHTML"`, "the tab morphs the shell")
	}
}

func TestPromptLineIsTheFirstNonBlankLine(t *testing.T) {
	cases := map[string]string{
		"":                       "",
		" \n\t\n ":               "",
		"Hola":                   "Hola",
		"  Hola mundo  ":         "Hola mundo",
		"\n\nPrimera\nSegunda":   "Primera",
		"Primera\r\nSegunda":     "Primera",
		"  \nTercera\n  Cuarta ": "Tercera",
	}
	for prompt, want := range cases {
		assert.Equal(t, want, promptLine(prompt), "promptLine(%q)", prompt)
	}
}

func TestBotsEmptyStateSaysHowToStart(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{}))

	for _, want := range []string{
		"Aún no hay bots",
		"Crea un bot y asígnale un directorio de trabajo.",
		"Antes necesitas un proveedor de chat.",
		"Configurar proveedores",
		"Nuevo bot",
	} {
		assert.Contains(t, html, want)
	}
	assert.Contains(t, html, `id="bots-rows"`, "the empty state sits in the rows container, so a refresh replaces it")
	assertMorphSwaps(t, html)

	providers := buttonWith(t, html, state.SectionPath(state.SectionProviders))
	assert.Contains(t, providers, `hx-target="closest [data-bots-shell]"`, "Configurar proveedores answers the shell")
	assert.Contains(t, providers, `hx-swap="morph:outerHTML"`)
}

func TestBotsNewButtonShowsThePlusWithoutChangingItsName(t *testing.T) {
	html := renderES(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "atlas", Name: "Atlas"}}}))
	assert.Contains(t, html, `aria-hidden="true">+ </span>Nuevo bot`, "the plus is decorative, so the button keeps its name")
}
