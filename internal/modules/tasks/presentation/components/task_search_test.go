package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

const searchTaskID = "7d3c2b1a-0000-4000-8000-0000000000cc"

// searchView is a running task shown by one page instance: the window of that instance is scoped to it.
func searchView(scope string) state.TaskDetailView {
	return state.TaskDetailView{
		Scope: scope,
		Task:  dto.TaskDTO{ID: searchTaskID, Title: "Tarea", Stage: state.StageWorking},
	}
}

func searchReply(results state.SearchResults) components.TaskSearchReply {
	return components.TaskSearchReply{TaskID: searchTaskID, Scope: "sc1", Query: results.Query, Results: results}
}

func TestTaskSearchWindowStartsHiddenAsADialogWithItsFilters(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskSearchWindow(searchView("sc1")))

	window := startTagOf(t, html, "data-task-search ")
	assert.Contains(t, window, " hidden", "the window is closed until it opens")
	assert.Contains(t, html, `role="dialog"`)
	assert.Contains(t, html, `aria-modal="true"`)
	for _, category := range []string{"all", "files", "content", "symbols", "actions"} {
		assert.Contains(t, html, `data-task-search-cat="`+category+`"`, "the filter %s", category)
	}
	assert.Contains(t, html, `aria-controls="task-search-list-sc1"`)
}

// The query is sent with the filter, debounced, and a request that is still in flight is replaced by the newer one.
func TestTaskSearchInputAsksTheResultsWithMorphAndDebounce(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskSearchWindow(searchView("sc1")))

	input := startTagOf(t, html, "data-task-search-input")
	assert.Contains(t, input, `hx-get="/tasks/`+searchTaskID+`/search?scope=sc1"`)
	assert.Contains(t, input, `delay:200ms`)
	assert.Contains(t, input, `hx-swap="morph:innerHTML"`)
	// One query in flight at a time, and the newest one next: an older query is never aborted (htmx logs each abort), and the
	// page drops a late answer whose query is no longer typed.
	assert.Contains(t, input, `hx-sync="this:queue last"`)
	assert.Contains(t, input, `hx-include="[data-task-search-cat-input]"`)
	assert.Contains(t, input, `role="combobox"`)
	assert.NotContains(t, html, `hx-swap="innerHTML"`, "the window swaps by morph only")
}

func TestTaskSearchResultsGroupsOptionsAndHighlightsTheMatches(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchAll, []state.SearchProject{{
		Name:     "Arregla el login",
		Scope:    "task:t1",
		Files:    []state.SearchFile{{Path: "src/login.go", Positions: []int{4, 5}, URL: "/tasks/x/file?path=src%2Flogin.go"}},
		Symbols:  []state.SearchSymbol{{Name: "Login", Kind: "function", Path: "src/login.go", Line: 7, URL: "/tasks/x/file?path=src%2Flogin.go"}},
		Indexing: true,
	}}, nil)

	html := renderIn(t, i18n.En, components.TaskSearchResults(searchReply(results)))

	assert.Contains(t, html, `role="listbox"`)
	assert.Contains(t, html, "Files", "the category group")
	assert.Contains(t, html, "Symbols", "the second category group")
	assert.Contains(t, html, `<mark class="task-search-hit">lo</mark>`)
	option := startTagOf(t, html, `data-key="task:t1:src/login.go"`)
	assert.Contains(t, option, `role="option"`)
	assert.Contains(t, option, `data-url="/tasks/x/file?path=src%2Flogin.go"`)
	assert.Contains(t, html, `data-line="7"`, "a symbol opens at its line")
	assert.Contains(t, html, "indexing", "the state of the project is reported")
}

// The reply names the query and the filter it answers, so the page can drop a reply to a query that is no longer typed.
func TestTaskSearchReplyMarksTheQueryAndFilterItAnswers(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchContent, nil, nil)

	html := renderIn(t, i18n.En, components.TaskSearchResults(searchReply(results)))

	reply := startTagOf(t, html, "data-search-reply")
	assert.Contains(t, reply, `data-q="login"`)
	assert.Contains(t, reply, `data-cat="content"`)
}

// The partial results notice is shown per project in each language of the window.
func TestTaskSearchResultsShowsThePartialResultsNoticeInEveryLanguage(t *testing.T) {
	t.Parallel()
	cases := map[i18n.Locale]string{
		i18n.En: "API: partial results: only the first matches are shown",
		i18n.Es: "API: resultados parciales: solo se muestran las primeras coincidencias",
		i18n.Zh: "API: 部分结果：仅显示前面的匹配",
		i18n.De: "API: Teilergebnisse: nur die ersten Treffer werden angezeigt",
		i18n.Fr: "API: résultats partiels : seules les premières correspondances sont affichées",
	}
	for locale, want := range cases {
		results := state.BuildSearchResults("login", state.SearchAll, []state.SearchProject{{Name: "API", FilesTruncated: true}}, nil)
		html := renderIn(t, locale, components.TaskSearchResults(searchReply(results)))
		assert.Contains(t, html, want, "the notice in %v", locale)
	}
}

func TestTaskSearchResultsSaysWhenNothingMatches(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("zzz", state.SearchAll, nil, nil)

	html := renderIn(t, i18n.En, components.TaskSearchResults(searchReply(results)))

	assert.Contains(t, html, "No results.")
	assert.NotContains(t, html, `role="option"`)
}

func TestTaskSearchResultsShowsTheErrorInTheWindow(t *testing.T) {
	t.Parallel()
	reply := searchReply(state.BuildSearchResults("login", state.SearchAll, nil, nil))
	reply.Error = "The search could not be completed."

	html := renderIn(t, i18n.En, components.TaskSearchResults(reply))

	assert.Contains(t, html, "The search could not be completed.")
	assert.Contains(t, html, `data-search-reply`, "the error still answers its query")
}

func TestTaskSearchActionsCarryTheirIdentifier(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("ter", state.SearchActions, nil, []state.SearchAction{
		{ID: "terminal", Label: "Open terminal in the worktree"},
	})

	html := renderIn(t, i18n.En, components.TaskSearchResults(searchReply(results)))

	assert.Contains(t, html, `data-search-action="terminal"`)
	assert.NotContains(t, html, `data-key=`, "an action opens no file")
}

func TestTaskSearchPreviewMarksTheLineOfTheHit(t *testing.T) {
	t.Parallel()
	preview := state.SearchPreview{Path: "src/login.go", Total: 4, Lines: []state.SearchPreviewLine{
		{Number: 2, Text: "two"},
		{Number: 3, Text: "three", Current: true},
	}}

	html := renderIn(t, i18n.En, components.TaskSearchPreview(components.TaskSearchPreviewReply{
		TaskID: searchTaskID, Key: "task:t1:src/login.go", Preview: preview,
	}))

	root := startTagOf(t, html, "data-preview-key")
	assert.Contains(t, root, `data-preview-key="task:t1:src/login.go"`)
	assert.Contains(t, html, "src/login.go")
	assert.Equal(t, 1, strings.Count(html, "data-preview-current"), "only the hit line is marked")
}

func TestTaskSearchButtonOpensTheWindowOfItsPage(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskSearchButton(searchView("sc1")))

	assert.Contains(t, html, "data-task-search-open")
	assert.Contains(t, html, `data-target="task-search-sc1"`)
	assert.Contains(t, html, `aria-haspopup="dialog"`)
}

// The editor's save, cancel, reload and overwrite swap by morph, as the rest of the page does.
func TestTaskFileEditorSwapsItsActionsByMorph(t *testing.T) {
	t.Parallel()
	editor := state.FileEditor{Scope: "sc1", TaskID: searchTaskID, Path: "a.go", Content: "x", Digest: "d", Version: "v", Conflict: "other"}

	html := renderIn(t, i18n.En, components.TaskFileEditor(editor))

	assert.NotContains(t, html, `hx-swap="innerHTML"`, "no flat swap is left in the editor")
	assert.Contains(t, startTagOf(t, html, "hx-post="), `hx-swap="morph:innerHTML"`, "save")
	assert.Contains(t, startTagOf(t, html, `hx-get="`+editor.ClosePath()+`"`), `hx-swap="morph:innerHTML"`, "cancel")
	reload := strings.ReplaceAll(editor.ReloadPath(), "&", "&amp;")
	assert.Contains(t, startTagOf(t, html, `hx-get="`+reload+`"`), `hx-swap="morph:innerHTML"`, "reload")
	require.Contains(t, html, "data-poll-guard")
}
