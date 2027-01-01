package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// searchProjects is one answer per project: the task's own worktree and one related project with a node that is offline.
func searchProjects() []state.SearchProject {
	return []state.SearchProject{
		{
			Name:   "Arregla el login",
			Scope:  "task:t1",
			IsTask: true,
			Files:  []state.SearchFile{{Path: "src/login.go", Positions: []int{4, 5}, InName: true, URL: "/tasks/t1/file?path=src%2Flogin.go"}},
			Content: []state.SearchContentFile{{
				Path:    "src/login.go",
				Total:   2,
				URL:     "/tasks/t1/file?path=src%2Flogin.go",
				Matches: []state.SearchMatch{{Line: 3, Col: 2, Len: 5, Snippet: "xlogin()"}, {Line: 9, Col: 1, Len: 5, Snippet: "login"}},
			}},
			Symbols: []state.SearchSymbol{{Name: "Login", Kind: "function", Path: "src/login.go", Line: 7, URL: "/tasks/t1/file?path=src%2Flogin.go"}},
		},
		{Name: "API", Scope: "ws:api", NodeOffline: true, Indexing: true},
	}
}

func TestParseSearchCategoryKeepsTheKnownFiltersAndDefaultsToAll(t *testing.T) {
	t.Parallel()
	assert.Equal(t, state.SearchSymbols, state.ParseSearchCategory("symbols"))
	assert.Equal(t, state.SearchAll, state.ParseSearchCategory("nope"))
	assert.Equal(t, state.SearchAll, state.ParseSearchCategory(""))
}

func TestBuildSearchResultsOfAnEmptyQueryAsksNothing(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("   ", state.SearchAll, searchProjects(), nil)
	assert.False(t, results.Searched)
	assert.Empty(t, results.Groups)
	assert.Equal(t, 0, results.Total)
}

func TestBuildSearchResultsGroupsByCategoryInTabOrderAndByProject(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchAll, searchProjects(), nil)

	require.True(t, results.Searched)
	require.Len(t, results.Groups, 3, "files, content and symbols; no action matches the query")
	assert.Equal(t, state.SearchFiles, results.Groups[0].Category)
	assert.Equal(t, state.SearchContent, results.Groups[1].Category)
	assert.Equal(t, state.SearchSymbols, results.Groups[2].Category)
	assert.Equal(t, "Arregla el login", results.Groups[0].Projects[0].Project)
	assert.Equal(t, 3, results.Total, "one file, one content file and one symbol; the related project has none")
}

func TestBuildSearchResultsKeepsOnlyTheChosenCategory(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchContent, searchProjects(), nil)

	require.Len(t, results.Groups, 1)
	assert.Equal(t, state.SearchContent, results.Groups[0].Category)
	assert.Equal(t, state.SearchContent, results.Category)
}

func TestContentItemOpensAtItsFirstMatchAndHighlightsIt(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchContent, searchProjects(), nil)

	item := results.Groups[0].Projects[0].Items[0]
	assert.Equal(t, "xlogin()", item.Label)
	assert.Equal(t, []int{1, 2, 3, 4, 5}, item.LabelHits, "the match starts at column 2, so its runes are 1..5")
	assert.Equal(t, 3, item.Line)
	assert.Equal(t, "src/login.go:3", item.Detail)
	assert.Equal(t, "task:t1:src/login.go", item.Key)
	assert.Equal(t, "login.go", item.Title)
	assert.Equal(t, "/tasks/t1/file?path=src%2Flogin.go", item.URL)
}

func TestFileItemHighlightsItsMatchedPathCharacters(t *testing.T) {
	t.Parallel()
	results := state.BuildSearchResults("login", state.SearchFiles, searchProjects(), nil)

	item := results.Groups[0].Projects[0].Items[0]
	assert.Equal(t, "src/login.go", item.Label)
	assert.Equal(t, []int{4, 5}, item.LabelHits)
	assert.Equal(t, 0, item.Line, "a file opens at its top")
}

func TestActionsAreFilteredByTheQueryIgnoringSpaces(t *testing.T) {
	t.Parallel()
	actions := []state.SearchAction{
		{ID: "changes", Label: "Ver cambios de la tarea"},
		{ID: "terminal", Label: "Abrir terminal"},
		{ID: "open-with", Label: "Abrir en el IDE"},
	}

	results := state.BuildSearchResults("ab ter", state.SearchActions, nil, actions)

	require.Len(t, results.Groups, 1)
	items := results.Groups[0].Projects[0].Items
	require.Len(t, items, 1)
	assert.Equal(t, "terminal", items[0].Action)
	assert.Equal(t, []int{0, 1, 6, 7, 8}, items[0].LabelHits, "a b t e r in order: a, b of Abrir, then t, e, r of terminal")
}

func TestNoticesNameEachProjectStateAndNoResultsIsEmpty(t *testing.T) {
	t.Parallel()
	projects := []state.SearchProject{{Name: "API", Scope: "ws:api", NodeOffline: true, Indexing: true}}

	results := state.BuildSearchResults("zzz", state.SearchAll, projects, nil)

	assert.Equal(t, 0, results.Total)
	assert.Empty(t, results.Groups)
	assert.True(t, results.Searched, "a query with no results is a search that answered nothing")
	require.Len(t, results.Notices, 2)
	assert.Equal(t, state.SearchNotice{Project: "API", Status: state.SearchNoticeIndexing}, results.Notices[0])
	assert.Equal(t, state.SearchNotice{Project: "API", Status: state.SearchNoticeOffline}, results.Notices[1])
}

func TestNoticesReportEveryStateOfAProject(t *testing.T) {
	t.Parallel()
	projects := []state.SearchProject{{
		Name: "P", Indexing: true, NodeNeedsUpdate: true, TimedOut: true, Failed: true,
	}}

	results := state.BuildSearchResults("p", state.SearchAll, projects, nil)

	assert.Equal(t, []state.SearchStatus{
		state.SearchNoticeIndexing,
		state.SearchNoticeNeedsUpdate,
		state.SearchNoticeTimedOut,
		state.SearchNoticeFailed,
	}, statusesOf(results.Notices))
}

// A project whose file or content search dropped matches beyond its limit says so, once per project; a complete project
// shows no such notice.
func TestNoticesReportTruncatedResultsOfEachProject(t *testing.T) {
	t.Parallel()
	projects := []state.SearchProject{
		{Name: "API", FilesTruncated: true},
		{Name: "Web", ContentTruncated: true},
		{Name: "Docs", Files: []state.SearchFile{{Path: "readme.md"}}},
	}

	results := state.BuildSearchResults("re", state.SearchAll, projects, nil)

	assert.Equal(t, []state.SearchNotice{
		{Project: "API", Status: state.SearchNoticeTruncated},
		{Project: "Web", Status: state.SearchNoticeTruncated},
	}, results.Notices)
}

func statusesOf(notices []state.SearchNotice) []state.SearchStatus {
	out := make([]state.SearchStatus, 0, len(notices))
	for _, notice := range notices {
		out = append(out, notice.Status)
	}
	return out
}

func TestSearchSegmentsGroupTheHighlightedRunes(t *testing.T) {
	t.Parallel()

	segments := state.SearchSegments("src/login.go", []int{4, 5, 6})

	assert.Equal(t, []state.SearchSegment{
		{Text: "src/"},
		{Text: "log", Hit: true},
		{Text: "in.go"},
	}, segments)
}

func TestSearchSegmentsIgnoreHitsOutsideTheText(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []state.SearchSegment{{Text: "ab"}}, state.SearchSegments("ab", []int{9, -1}))
}

func TestSearchKeyJoinsTheProjectAndThePath(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ws:x:a/b.go", state.SearchKey("ws:x", "a/b.go"))
}
