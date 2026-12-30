package components

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// keyedTarget is the picker of a bot's knowledge sources, with a load that reads no screen (the card is rendered from the
// screen given).
func keyedTarget(botID string) folderpicker.Target {
	return KnowledgePickerTarget(botID, func(context.Context) state.KnowledgeSourcesScreen { return state.KnowledgeSourcesScreen{} })
}

func TestKnowledgeSourcesIsACardWithItsAddButtonFromTheServer(t *testing.T) {
	html := renderES(t, KnowledgeSourcesCard(state.KnowledgeSourcesScreen{BotID: "bot-a", Sources: []state.KnowledgeSourceRow{
		{Kind: "folder", Locator: "/work/docs"},
	}}, keyedTarget("bot-a"), false))
	card := cardOf(t, html, "data-knowledge-sources")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, "Fuentes de conocimiento", "the card is titled with the sources")
	assert.Contains(t, card, "Añadir del servidor", "the add button sits in the card")
	assert.Contains(t, card, `hx-get="/bots/bot/bot-a/knowledge/picker"`, "the button opens the bot's picker")
	assert.Contains(t, card, "Carpeta: /work/docs", "the persisted source is listed with its kind in the language of the screen")
}

func TestRunningIngestPollsItsOwnRefreshWithMorph(t *testing.T) {
	screen := state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "file", Locator: "/work/notes.md", State: state.KnowledgeJobRunning},
	}}
	card := cardOf(t, renderES(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false)), "data-knowledge-sources")

	assert.Contains(t, card, `hx-get="/bots/bot/bot-a/knowledge/sources"`, "the card refreshes from its own route")
	assert.Contains(t, card, `hx-trigger="every 2s"`)
	assert.Contains(t, card, `hx-swap="morph:outerHTML"`, "the refresh morphs, never swaps flat")
	assert.Contains(t, card, `hx-sync="this:replace"`)
}

func TestSettledIngestsDoNotPoll(t *testing.T) {
	screen := state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "file", Locator: "/work/notes.md", State: state.KnowledgeJobDone},
		{Kind: "file", Locator: "/work/bin.dat", State: state.KnowledgeJobFailed, Failure: state.FailureNotText},
	}}
	card := cardOf(t, renderES(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false)), "data-knowledge-sources")

	assert.NotContains(t, card, "hx-trigger", "nothing runs, so nothing polls")
	assert.NotContains(t, card, "hx-get=\"/bots/bot/bot-a/knowledge/sources\"")
}

func TestJobOutcomesShowTheirWarningsAndTheirError(t *testing.T) {
	screen := state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "folder", Locator: "/work/docs", State: state.KnowledgeJobDone, Notes: []state.KnowledgeNote{{Code: state.NoteProtectedLeft, Count: 2}}},
		{Kind: "file", Locator: "/work/bin.dat", State: state.KnowledgeJobFailed, Failure: state.FailureNotText},
	}}
	card := cardOf(t, renderES(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false)), "data-knowledge-sources")

	assert.Contains(t, card, "Listo", "a done ingest says so")
	assert.Contains(t, card, "2 ficheros protegidos omitidos", "the warnings of the reading are shown, translated")
	assert.Contains(t, card, "Error", "a failed ingest says so")
	assert.Contains(t, card, "es binario o no es texto UTF-8", "the reason of the failure is shown, translated")
}

func TestThePickerStaysOutsideThePolledCard(t *testing.T) {
	html := renderES(t, KnowledgeSourcesSection(state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "file", Locator: "/work/notes.md", State: state.KnowledgeJobRunning},
	}}, keyedTarget("bot-a")))
	card := cardOf(t, html, "data-knowledge-sources")

	assert.NotContains(t, card, `id="`+domID("bot-knowledge-picker", "bot-a")+`"`, "a refresh of the card would close an open picker")
	assert.Contains(t, html, `id="`+domID("bot-knowledge-picker", "bot-a")+`"`, "the picker container is on the tab")
}

func TestRefreshedCardIsMorphedOutOfBand(t *testing.T) {
	html := renderES(t, KnowledgeSourcesCard(state.KnowledgeSourcesScreen{BotID: "bot-a"}, keyedTarget("bot-a"), true))
	card := cardOf(t, html, "data-knowledge-sources")

	assert.Contains(t, card, `hx-swap-oob="morph"`, "the picker's choice refreshes the card out of band, morphed")
}

func TestKnowledgeSourcesLabelsAreInEveryLanguage(t *testing.T) {
	want := map[string]string{
		"en": "Knowledge sources",
		"es": "Fuentes de conocimiento",
		"zh": "知识来源",
		"de": "Wissensquellen",
		"fr": "Sources de connaissances",
	}
	for code, title := range want {
		ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
		assert.Equal(t, title, msgKnowledgeSourcesTitle.T(ctx), code)
		assert.NotEmpty(t, msgAddFromServer.T(ctx), code)
	}
	require.NotEqual(t, msgAddFromServer.En, msgAddFromServer.Es)
}

// The kind of a source is named in the language of the screen, not by its raw key: a file and a folder are "Fichero" and "Carpeta" in
// Spanish and "File" and "Folder" in English.
func TestKnowledgeSourcesNameTheirKindInTheLanguageOfTheScreen(t *testing.T) {
	screen := state.KnowledgeSourcesScreen{BotID: "bot-a",
		Sources: []state.KnowledgeSourceRow{{Kind: "folder", Locator: "/work/docs"}},
		Jobs:    []state.KnowledgeJobRow{{Kind: "file", Locator: "/work/notes.md", State: state.KnowledgeJobDone}},
	}
	es := cardOf(t, renderES(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false)), "data-knowledge-sources")
	assert.Contains(t, es, "Carpeta: /work/docs")
	assert.Contains(t, es, "Fichero: /work/notes.md")
	assert.NotContains(t, es, "folder:", "the raw kind key is not shown")
	assert.NotContains(t, es, "file:", "the raw kind key is not shown")

	ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang=en"))
	var buf bytes.Buffer
	require.NoError(t, KnowledgeSourcesCard(screen, keyedTarget("bot-a"), false).Render(ctx, &buf))
	en := cardOf(t, buf.String(), "data-knowledge-sources")
	assert.Contains(t, en, "Folder: /work/docs")
	assert.Contains(t, en, "File: /work/notes.md")
}

// The picker of the knowledge tab picks files and folders, so it is titled for both in every language.
func TestKnowledgePickerIsTitledForFilesAndFolders(t *testing.T) {
	html := renderES(t, folderpicker.Picker(folderpicker.View{Open: true, Path: "/work"}, keyedTarget("bot-a")))

	assert.Contains(t, html, "Elegir fichero o carpeta", "the open picker names what it picks")
	assert.NotContains(t, html, "Elegir carpeta")
}

// Two bots' knowledge tabs open at once never share a DOM id: the card and its picker belong to their bot.
func TestEachBotsKnowledgeCardAndPickerHaveTheirOwnIds(t *testing.T) {
	html := renderES(t, KnowledgeSourcesSection(state.KnowledgeSourcesScreen{BotID: "bot-a"}, keyedTarget("bot-a")))

	assert.Contains(t, html, `id="`+domID("bot-knowledge-sources", "bot-a")+`"`)
	assert.Contains(t, html, `id="`+domID("bot-knowledge-picker", "bot-a")+`"`)
	assert.NotContains(t, html, `id="bot-knowledge-picker"`, "no static picker id is shared between bots")
	assert.NotContains(t, html, `id="bot-knowledge-sources"`, "no static card id is shared between bots")
}

// The card's children do not inherit its polling sync: an add request of the card is not replaced by the card's own refresh.
func TestTheCardDoesNotPassItsSyncToItsChildren(t *testing.T) {
	card := cardOf(t, renderES(t, KnowledgeSourcesCard(state.KnowledgeSourcesScreen{BotID: "bot-a", Jobs: []state.KnowledgeJobRow{
		{Kind: "file", Locator: "/work/notes.md", State: state.KnowledgeJobRunning},
	}}, keyedTarget("bot-a"), false)), "data-knowledge-sources")

	assert.Contains(t, card, `hx-disinherit="hx-sync"`)
}
