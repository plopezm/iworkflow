package components

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// Every bots screen is refreshed by morphing: an htmx swap replaces the element by its new render and keeps what the
// morph matches (focus, open menus, what the user typed). A plain outerHTML or innerHTML loses all of it. These tests
// render each screen and its editors, and fail on any plain swap or on a repeated element without its own stable id.

var (
	swapAttr = regexp.MustCompile(`hx-swap="([^"]*)"`)
	oobAttr  = regexp.MustCompile(`hx-swap-oob="([^"]*)"`)
	idAttr   = regexp.MustCompile(`\sid="([^"]*)"`)
)

// morphSwaps are the swaps a bots screen may use: the morph of the element or of its children, and none, for an answer
// whose outcome comes out of band.
var morphSwaps = map[string]bool{"morph:outerHTML": true, "morph:innerHTML": true, "none": true}

// renderComponent returns the HTML of one component.
func renderComponent(t *testing.T, component templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &buf))
	return buf.String()
}

// assertMorphSwaps fails for every swap of the render that is not a morph, and for every out-of-band swap that is not one.
func assertMorphSwaps(t *testing.T, html string) {
	t.Helper()
	for _, m := range swapAttr.FindAllStringSubmatch(html, -1) {
		assert.True(t, morphSwaps[m[1]], "hx-swap=%q is a plain swap: the bots screens must morph", m[1])
	}
	for _, m := range oobAttr.FindAllStringSubmatch(html, -1) {
		assert.Equal(t, "morph", m[1], "hx-swap-oob=%q is a plain swap: out-of-band swaps must morph too", m[1])
	}
}

// elementID returns the id of the element whose opening tag carries marker, and fails when there is none.
func elementID(t *testing.T, html string, marker string) string {
	t.Helper()
	at := strings.Index(html, marker)
	require.GreaterOrEqual(t, at, 0, "no element carries %s", marker)
	start := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	m := idAttr.FindStringSubmatch(html[start : at+end])
	require.NotNil(t, m, "the element carrying %s has no id", marker)
	require.NotEmpty(t, m[1], "the element carrying %s has an empty id", marker)
	return m[1]
}

// assertDistinctStableIDs checks that two items get two ids, and that one item keeps its id on every render.
func assertDistinctStableIDs(t *testing.T, render func(key string) string, keyA string, keyB string, marker string) {
	t.Helper()
	first := elementID(t, render(keyA), marker)
	second := elementID(t, render(keyB), marker)
	assert.NotEqual(t, first, second, "two items share the id %q: a morph would carry one item's state into the other", first)
	assert.Equal(t, first, elementID(t, render(keyA), marker), "the id of an item changes between renders")
}

func TestBotsListSwapsMorph(t *testing.T) {
	list := renderComponent(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "bot-a", Name: "A"}, {ID: "bot-b", Name: "B"}}}))
	assertMorphSwaps(t, list)
	assert.Contains(t, list, "morph:outerHTML", "the new-bot button morphs the list")
	assertDistinctStableIDs(t, func(key string) string {
		return renderComponent(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: key, Name: key}}}))
	}, "bot-a", "bot-b", `data-bot="`)
}

func TestBotsEditorSwapsMorphAndKeepsItsOwnID(t *testing.T) {
	editor := func(key string) string {
		form := state.BotForm{Existing: key != "", Name: key}
		return renderComponent(t, Bots(state.BotsScreen{Editor: &form}))
	}
	assertMorphSwaps(t, editor("new"))
	detail := func(key string) string {
		return renderComponent(t, BotDetail(state.BotDetail{ID: key, Bot: state.BotView{ID: key, Name: key}, Editor: &state.BotForm{Existing: true, Name: key}}))
	}
	assertMorphSwaps(t, detail("bot-a"))
	assertDistinctStableIDs(t, detail, "bot-a", "bot-b", `data-bot-editor`)
}

func TestBotDetailSwapsMorphAndExceptionsHaveStableIDs(t *testing.T) {
	detail := func(exceptions ...state.ExceptionRow) string {
		return renderComponent(t, BotDetail(state.BotDetail{ID: "bot-a", Bot: state.BotView{ID: "bot-a", Name: "A"}, Exceptions: exceptions}))
	}
	assertMorphSwaps(t, detail())
	assertMorphSwaps(t, detail(state.ExceptionRow{Host: "fileserver.lan", Port: 8080, PortText: "8080"}))
	html := detail(
		state.ExceptionRow{Host: "fileserver.lan", Port: 8080, PortText: "8080"},
		state.ExceptionRow{Host: "nas.lan", Port: 8080, PortText: "8080"},
	)
	assert.NotEqual(t,
		elementID(t, html, `data-bot-exception="fileserver.lan:8080"`),
		elementID(t, html, `data-bot-exception="nas.lan:8080"`),
		"two exceptions share an id")
}

func TestProvidersSwapMorphAndEditorsKeepTheirOwnID(t *testing.T) {
	screen := func(form *state.ProviderForm) string {
		return renderComponent(t, Providers(state.ProvidersScreen{Rows: []state.ProviderRow{{ID: "prov-a", Name: "A", Kind: "openai", Credential: "api_key"}}, Editor: form}))
	}
	assertMorphSwaps(t, screen(nil))
	assertMorphSwaps(t, screen(&state.ProviderForm{}))
	assertMorphSwaps(t, screen(&state.ProviderForm{ID: "prov-a", Name: "A", Kind: "openai", Credential: "api_key"}))

	assertDistinctStableIDs(t, func(key string) string {
		return screen(&state.ProviderForm{ID: key, Name: key, Kind: "openai", Credential: "api_key"})
	}, "prov-a", "prov-b", `data-provider-form`)
	assertDistinctStableIDs(t, func(key string) string {
		return renderComponent(t, Providers(state.ProvidersScreen{Rows: []state.ProviderRow{{ID: key, Name: key}}}))
	}, "prov-a", "prov-b", `data-provider="`)
}

func TestMemorySwapMorphAndEditorsKeepTheirOwnID(t *testing.T) {
	screen := func(editor *state.MemoryForm, rows ...state.MemoryRow) string {
		return renderComponent(t, Memory(state.MemoryScreen{BotID: "bot-a", BotName: "A", Rows: rows, Editor: editor}))
	}
	assertMorphSwaps(t, screen(nil, state.MemoryRow{ID: "mem-a", Content: "a"}))
	assertMorphSwaps(t, screen(&state.MemoryForm{ID: "mem-a", Content: "a"}))
	assertDistinctStableIDs(t, func(key string) string {
		return screen(&state.MemoryForm{ID: key, Content: key})
	}, "mem-a", "mem-b", `data-memory-editor`)
	assertDistinctStableIDs(t, func(key string) string {
		return screen(nil, state.MemoryRow{ID: key, Content: key})
	}, "mem-a", "mem-b", `data-memory="`)
}

func TestSkillsSwapMorphAndEditorsKeepTheirOwnID(t *testing.T) {
	screen := func(editor *state.SkillForm, rows ...state.SkillRow) string {
		return renderComponent(t, Skills(state.SkillsScreen{BotID: "bot-a", BotName: "A", Rows: rows, Editor: editor}))
	}
	assertMorphSwaps(t, screen(nil, state.SkillRow{Name: "alpha", Kind: "markdown", Instructions: "x"}))
	assertMorphSwaps(t, screen(&state.SkillForm{Original: "alpha", Name: "alpha"}))
	assertDistinctStableIDs(t, func(key string) string {
		return screen(&state.SkillForm{Original: key, Name: key})
	}, "alpha", "beta", `data-skill-editor`)
	assertDistinctStableIDs(t, func(key string) string {
		return screen(nil, state.SkillRow{Name: key, Kind: "markdown"})
	}, "alpha", "beta", `data-skill="`)
}

func TestWebSearchSwapsMorph(t *testing.T) {
	assertMorphSwaps(t, renderComponent(t, WebSearch(state.WebScreen{})))
	assertMorphSwaps(t, renderComponent(t, WebSearch(state.WebScreen{Settings: state.WebSearchForm{Configured: true, Provider: "tavily", HasKey: true}})))
}

func TestPermissionsSwapMorph(t *testing.T) {
	view := state.PermissionsScreen{
		Open:   []state.PermissionRow{{ID: "req-a", BotName: "A", Action: "write", Target: "/x"}},
		Grants: []state.GrantRow{{ID: "grant-a", BotName: "A", Action: "write", Target: "/x"}},
	}
	assertMorphSwaps(t, renderComponent(t, Permissions(view)))
	assertMorphSwaps(t, renderComponent(t, PermissionsAnswer(view)))
	assertMorphSwaps(t, renderComponent(t, PermissionsActionAnswer(view)))
}

func TestProviderEditorSwapsMorph(t *testing.T) {
	assertMorphSwaps(t, renderComponent(t, ProviderEditor(state.ProviderForm{ID: "prov-a", Name: "A", Kind: "openai", Credential: "api_key"})))
}

// openingTag returns the opening tag of the element whose tag carries marker.
func openingTag(t *testing.T, html string, marker string) string {
	t.Helper()
	at := strings.Index(html, marker)
	require.GreaterOrEqual(t, at, 0, "no element carries %s", marker)
	start := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	return html[start : at+end+1]
}

func TestSchedulesSwapsMorphAndKeepTheirOwnID(t *testing.T) {
	screen := func(editor *state.ScheduleForm, rows ...state.ScheduleRow) string {
		return renderComponent(t, Schedules(state.SchedulesScreen{BotID: "bot-a", BotName: "A", Rows: rows, Editor: editor}))
	}
	assertMorphSwaps(t, screen(nil, state.ScheduleRow{ID: "sch-a", Name: "A", Status: state.ScheduleActive}))
	assertMorphSwaps(t, screen(&state.ScheduleForm{ID: "sch-a", Name: "A"}))
	assertDistinctStableIDs(t, func(key string) string {
		return screen(nil, state.ScheduleRow{ID: key, Name: key, Status: state.ScheduleActive})
	}, "sch-a", "sch-b", `data-schedule="`)
	assertDistinctStableIDs(t, func(key string) string {
		return screen(&state.ScheduleForm{ID: key, Name: key})
	}, "sch-a", "sch-b", `data-schedule-editor`)
}

// The live part of the screen refreshes itself: it holds the schedules and the run history, morphs its content, syncs on
// itself (a newer poll aborts the one in flight) and keeps the details the reader opened. Its answer carries the content only,
// and every action on a card or a run morphs the screen.
func TestScheduleLivePollMorphsItsContent(t *testing.T) {
	view := state.SchedulesScreen{BotID: "bot-a", BotName: "A", Executions: []state.ExecutionRow{
		{ID: "run-a", ScheduleName: "A", Origin: "scheduled", Status: state.ExecutionRunning, StartedAt: "2026-12-23 10:00", Stoppable: true},
	}}
	page := renderComponent(t, Schedules(view))
	assertMorphSwaps(t, page)
	assert.Contains(t, page, "data-keep-details", "the details of the screen survive a refresh")

	poll := openingTag(t, page, "data-schedule-live")
	assert.Contains(t, poll, `hx-get="/bots/bot/bot-a/schedules/live"`)
	assert.Contains(t, poll, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, poll, `hx-sync="this:replace"`)
	assert.Contains(t, poll, "every 5s")

	content := renderComponent(t, ScheduleLiveContent(view))
	assertMorphSwaps(t, content)
	assert.Contains(t, content, `hx-post="/bots/bot/bot-a/schedules/executions/run-a/stop"`)
	assertDistinctStableIDs(t, func(key string) string {
		return renderComponent(t, ScheduleLiveContent(state.SchedulesScreen{BotID: "bot-a", Executions: []state.ExecutionRow{{ID: key, Status: state.ExecutionSucceeded}}}))
	}, "run-a", "run-b", `data-execution="`)
}
