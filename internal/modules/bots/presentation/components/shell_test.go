package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The shell of the bots screens: the global section row (S3) and the bot's header and tab row (S5). Each navigation answers
// the whole shell and morphs it, so the row and the header keep their elements and only the panel changes.

// renderES renders a component in Spanish, the language the shell labels are asserted in.
func renderES(t *testing.T, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang=es"))
	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))
	return buf.String()
}

// sectionRowItem returns the markup of the section button of one section.
func sectionRowItem(t *testing.T, html string, section state.Section) string {
	t.Helper()
	at := strings.Index(html, `hx-get="`+state.SectionPath(section)+`"`)
	require.GreaterOrEqual(t, at, 0, "the section row has no button for %s", section)
	start := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	return html[start : at+end+1]
}

// tabItem returns the markup of the bot tab button of one tab.
func tabItem(t *testing.T, html string, tab state.BotTab, id string) string {
	t.Helper()
	at := strings.Index(html, `hx-get="`+state.BotTabURL(id, tab)+`"`)
	require.GreaterOrEqual(t, at, 0, "the tab row has no button for %s", tab)
	start := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	return html[start : at+end+1]
}

func TestSectionRowShowsTheOpenPermissionCount(t *testing.T) {
	open := renderES(t, SectionScreen(state.SectionRow{Active: state.SectionBots, Pending: 2}, templ.NopComponent))
	assert.Contains(t, open, "Permisos (2)", "the permissions section shows how many requests are open")

	none := renderES(t, SectionScreen(state.SectionRow{Active: state.SectionBots, Pending: 0}, templ.NopComponent))
	assert.NotContains(t, none, "Permisos (0)", "a zero count is omitted")
	assert.Contains(t, none, "Permisos<", "the permissions section keeps its name without a count")
	assert.NotContains(t, none, "Permisos (", "no count is shown at zero")
}

func TestSectionRowSelectsTheOpenSection(t *testing.T) {
	html := renderES(t, SectionScreen(state.SectionRow{Active: state.SectionProviders}, templ.NopComponent))
	assert.Contains(t, sectionRowItem(t, html, state.SectionProviders), "tab-selected", "the open section is selected")
	for _, section := range []state.Section{state.SectionBots, state.SectionPermissions, state.SectionWeb} {
		assert.NotContains(t, sectionRowItem(t, html, section), "tab-selected", "%s is not open", section)
	}
}

func TestSectionRowMorphsTheShell(t *testing.T) {
	html := renderES(t, SectionScreen(state.SectionRow{Active: state.SectionBots}, templ.NopComponent))
	assertMorphSwaps(t, html)
	for _, section := range state.SectionOrder() {
		item := sectionRowItem(t, html, section)
		assert.Contains(t, item, `hx-target="closest [data-bots-shell]"`, "%s replaces the shell it belongs to", section)
		assert.Contains(t, item, `hx-swap="morph:outerHTML"`, "%s morphs the shell", section)
	}
}

func TestBotTabsListTheSixTabsInOrder(t *testing.T) {
	html := renderES(t, BotScreen(state.BotHeader{ID: "atlas", Name: "Atlas", Active: state.BotTabChat}, templ.NopComponent))
	want := []string{"Chat", "Conocimiento", "Automatizaciones", "Conexiones", "Historial", "Ajustes"}
	last := -1
	for _, label := range want {
		at := strings.Index(html, ">"+label+"<")
		require.GreaterOrEqual(t, at, 0, "the tab %s is missing", label)
		assert.Greater(t, at, last, "the tab %s is out of order", label)
		last = at
	}
}

func TestBotTabsSelectTheOpenTabAndMorphOnlyThePanel(t *testing.T) {
	html := renderES(t, BotScreen(state.BotHeader{ID: "atlas", Name: "Atlas", Active: state.BotTabHistory}, templ.NopComponent))
	assertMorphSwaps(t, html)
	for _, tab := range state.BotTabOrder() {
		item := tabItem(t, html, tab, "atlas")
		assert.Contains(t, item, `hx-target="closest [data-bots-shell]"`, "%s replaces the shell of its bot", tab)
		assert.Contains(t, item, `hx-swap="morph:outerHTML"`, "%s morphs the shell", tab)
		if tab == state.BotTabHistory {
			assert.Contains(t, item, `tab-selected`, "the open tab is selected")
		} else {
			assert.NotContains(t, item, `tab-selected`, "%s is not open", tab)
		}
	}
}

func TestBotHeaderShowsBackNameStatusAndModel(t *testing.T) {
	active := renderES(t, BotScreen(state.BotHeader{ID: "atlas", Name: "Atlas", ChatProvider: "Anthropic", ChatModel: "claude", Active: state.BotTabChat}, templ.NopComponent))
	assert.Contains(t, active, "‹ Bots", "the header offers the way back to the bots")
	assert.Contains(t, active, `data-dock-reuse="bots"`, "the way back reuses the open Bots tab")
	assert.Contains(t, active, "Atlas")
	assert.Contains(t, active, "Activo", "an active bot shows its status")
	assert.Contains(t, active, "Anthropic · claude", "the header names the model")

	paused := renderES(t, BotScreen(state.BotHeader{ID: "atlas", Name: "Atlas", Paused: true, Active: state.BotTabChat}, templ.NopComponent))
	assert.Contains(t, paused, "Pausado", "a paused bot shows its status")
}

func TestBotShellMorphsItsHeaderAndTabsKeepingIDs(t *testing.T) {
	html := renderES(t, BotScreen(state.BotHeader{ID: "atlas", Name: "Atlas", Active: state.BotTabChat}, templ.NopComponent))
	assert.Contains(t, html, `data-bots-shell`, "the shell carries the target of its navigation")
	assert.Contains(t, html, `id="bot-header-atlas"`, "the header has a stable id for the answers that change it")
}
