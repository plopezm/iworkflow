package state

import (
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The search window of a running task (S2, S4, S6, S9). The composition root fills SearchProject from the search of the
// task and its related projects; this file groups, filters and highlights the answer for the window. It is plain Go: the
// window's text lives in the components package.

const (
	// MaxSearchQuery is the longest query the window sends, in characters. A longer one is refused before any project is asked.
	MaxSearchQuery = 200
	// PreviewRadius is the number of lines a preview shows on each side of the line it was asked for.
	PreviewRadius = 8
)

// SearchCategory is one filter of the window. Tab cycles through them in the order of SearchCategories.
type SearchCategory string

const (
	SearchAll     SearchCategory = "all"
	SearchFiles   SearchCategory = "files"
	SearchContent SearchCategory = "content"
	SearchSymbols SearchCategory = "symbols"
	SearchActions SearchCategory = "actions"
)

// SearchCategories is the order of the filters, the order Tab follows. The first one is All, which shows every category.
var SearchCategories = []SearchCategory{SearchAll, SearchFiles, SearchContent, SearchSymbols, SearchActions}

// ParseSearchCategory reads the filter of a request. An unknown or empty one is All.
func ParseSearchCategory(raw string) SearchCategory {
	for _, category := range SearchCategories {
		if string(category) == raw {
			return category
		}
	}
	return SearchAll
}

// SearchStatus names a state of one project that the window reports in its status line.
type SearchStatus string

const (
	SearchNoticeIndexing    SearchStatus = "indexing"
	SearchNoticeOffline     SearchStatus = "offline"
	SearchNoticeNeedsUpdate SearchStatus = "needs_update"
	SearchNoticeTimedOut    SearchStatus = "timed_out"
	SearchNoticeTruncated   SearchStatus = "truncated"
	SearchNoticeFailed      SearchStatus = "failed"
)

// SearchProject is what one project of the task (its worktree or a related workspace) answered.
type SearchProject struct {
	Name   string
	Scope  string
	IsTask bool

	Files            []SearchFile
	FilesTruncated   bool
	Content          []SearchContentFile
	ContentTruncated bool
	Symbols          []SearchSymbol

	Indexing        bool
	NodeOffline     bool
	NodeNeedsUpdate bool
	TimedOut        bool
	Failed          bool
}

// SearchFile is a file whose path matched. Positions are the 0-based rune indexes of the matched characters of Path.
type SearchFile struct {
	Path      string
	Positions []int
	InName    bool
	URL       string
}

// SearchContentFile is a file whose content matched, with its matches.
type SearchContentFile struct {
	Path    string
	Total   int
	Matches []SearchMatch
	URL     string
}

// SearchMatch is one match: its 1-based line, its 1-based column, its length in characters and the text of its line.
type SearchMatch struct {
	Line    int
	Col     int
	Len     int
	Snippet string
}

// SearchSymbol is a declaration whose name matched.
type SearchSymbol struct {
	Name string
	Kind string
	Path string
	Line int
	URL  string
}

// SearchItem is one row of the window. Label is the text shown, and LabelHits the 0-based rune indexes of its highlighted
// characters. Opening a file item needs Key, Title, URL, Scope, Path and Line; an action item names its Action instead.
type SearchItem struct {
	Category  SearchCategory
	Label     string
	LabelHits []int
	Detail    string
	Kind      string

	Key    string
	Title  string
	URL    string
	Scope  string
	Path   string
	Line   int
	Action string
}

// SearchProjectGroup holds the items of one project in one category.
type SearchProjectGroup struct {
	Project string
	Items   []SearchItem
}

// SearchGroup is one category of the answer, with its projects in their order.
type SearchGroup struct {
	Category SearchCategory
	Projects []SearchProjectGroup
}

// SearchNotice is a state of one project, shown in the status line of the window.
type SearchNotice struct {
	Project string
	Status  SearchStatus
}

// SearchAction is an action the window offers: its identifier and its label in the request language.
type SearchAction struct {
	ID    string
	Label string
}

// SearchResults is the answer of the window to one query and filter.
type SearchResults struct {
	Query    string
	Category SearchCategory
	// Searched is false for an empty query: the window then shows its hint and asks nothing.
	Searched bool
	Groups   []SearchGroup
	Notices  []SearchNotice
	// Total is the number of items of all the groups.
	Total int
}

// SearchPreview is the text around a line of a file of the task or of a related project.
type SearchPreview struct {
	Path  string
	Total int
	Lines []SearchPreviewLine
}

// SearchPreviewLine is one line of a preview. Current marks the line the preview was asked for.
type SearchPreviewLine struct {
	Number  int
	Text    string
	Current bool
}

// SearchSegment is a run of text, highlighted or not.
type SearchSegment struct {
	Text string
	Hit  bool
}

// SearchKey identifies a file of a project in the file panel of the task: the project and the path.
func SearchKey(scope string, filePath string) string {
	return scope + ":" + filePath
}

// BuildSearchResults groups the answer of the projects for the window. The categories follow SearchCategories without All,
// and each one lists its projects in their order. Actions are matched against the query here; the other categories are
// already matched by the search. An empty query yields an answer with no groups.
func BuildSearchResults(query string, category SearchCategory, projects []SearchProject, actions []SearchAction) SearchResults {
	trimmed := strings.TrimSpace(query)
	results := SearchResults{Query: trimmed, Category: category, Searched: trimmed != ""}
	if !results.Searched {
		return results
	}
	for _, categoryOf := range SearchCategories[1:] {
		if category != SearchAll && category != categoryOf {
			continue
		}
		group := SearchGroup{Category: categoryOf}
		if categoryOf == SearchActions {
			if items := actionItems(trimmed, actions); len(items) > 0 {
				group.Projects = append(group.Projects, SearchProjectGroup{Items: items})
				results.Total += len(items)
			}
		} else {
			for _, project := range projects {
				items := itemsOf(categoryOf, project, trimmed)
				if len(items) == 0 {
					continue
				}
				group.Projects = append(group.Projects, SearchProjectGroup{Project: project.Name, Items: items})
				results.Total += len(items)
			}
		}
		if len(group.Projects) > 0 {
			results.Groups = append(results.Groups, group)
		}
	}
	for _, project := range projects {
		results.Notices = append(results.Notices, noticesOf(project)...)
	}
	return results
}

// itemsOf returns the rows of one project in one category.
func itemsOf(category SearchCategory, project SearchProject, query string) []SearchItem {
	var items []SearchItem
	switch category {
	case SearchFiles:
		for _, file := range project.Files {
			items = append(items, fileItem(category, project, file.Path, file.URL, validHits(file.Positions, file.Path), 0, "file"))
		}
	case SearchContent:
		for _, file := range project.Content {
			if len(file.Matches) == 0 {
				continue
			}
			first := file.Matches[0]
			hits := rangeHits(first.Col-1, first.Len, first.Snippet)
			item := fileItem(category, project, file.Path, file.URL, hits, first.Line, "content")
			item.Label = first.Snippet
			items = append(items, item)
		}
	case SearchSymbols:
		for _, symbol := range project.Symbols {
			item := fileItem(category, project, symbol.Path, symbol.URL, subsequenceHits(query, symbol.Name), symbol.Line, symbol.Kind)
			item.Label = symbol.Name
			items = append(items, item)
		}
	}
	return items
}

// fileItem is a row that opens a file of a project at a line (0 for the top).
func fileItem(category SearchCategory, project SearchProject, filePath string, url string, hits []int, line int, kind string) SearchItem {
	detail := filePath
	if line > 0 {
		detail = filePath + ":" + strconv.Itoa(line)
	}
	return SearchItem{
		Category:  category,
		Label:     filePath,
		LabelHits: hits,
		Detail:    detail,
		Kind:      kind,
		Key:       SearchKey(project.Scope, filePath),
		Title:     path.Base(filePath),
		URL:       url,
		Scope:     project.Scope,
		Path:      filePath,
		Line:      line,
	}
}

// actionItems returns the actions whose label holds the query characters in order, ignoring spaces.
func actionItems(query string, actions []SearchAction) []SearchItem {
	var items []SearchItem
	for _, action := range actions {
		hits := subsequenceHits(query, action.Label)
		if hits == nil {
			continue
		}
		items = append(items, SearchItem{Category: SearchActions, Label: action.Label, LabelHits: hits, Action: action.ID})
	}
	return items
}

// noticesOf lists the states of one project, in the order the window shows them.
func noticesOf(project SearchProject) []SearchNotice {
	var notices []SearchNotice
	add := func(status SearchStatus, when bool) {
		if when {
			notices = append(notices, SearchNotice{Project: project.Name, Status: status})
		}
	}
	add(SearchNoticeIndexing, project.Indexing)
	add(SearchNoticeOffline, project.NodeOffline)
	add(SearchNoticeNeedsUpdate, project.NodeNeedsUpdate)
	add(SearchNoticeTimedOut, project.TimedOut)
	add(SearchNoticeTruncated, project.FilesTruncated || project.ContentTruncated)
	add(SearchNoticeFailed, project.Failed)
	return notices
}

// SearchSegments splits text into runs, marking the runs whose rune indexes are in hits. Hits outside the text are ignored.
func SearchSegments(text string, hits []int) []SearchSegment {
	marked := make(map[int]bool, len(hits))
	for _, index := range hits {
		marked[index] = true
	}
	var segments []SearchSegment
	var run strings.Builder
	runHit := false
	flush := func() {
		if run.Len() > 0 {
			segments = append(segments, SearchSegment{Text: run.String(), Hit: runHit})
			run.Reset()
		}
	}
	for index, r := range []rune(text) {
		hit := marked[index]
		if hit != runHit {
			flush()
			runHit = hit
		}
		run.WriteRune(r)
	}
	flush()
	if segments == nil {
		segments = []SearchSegment{}
	}
	return segments
}

// validHits keeps the positions that fall inside text.
func validHits(positions []int, text string) []int {
	length := utf8.RuneCountInString(text)
	var hits []int
	for _, position := range positions {
		if position >= 0 && position < length {
			hits = append(hits, position)
		}
	}
	return hits
}

// rangeHits returns the rune indexes from start for length runes, clipped to text.
func rangeHits(start int, length int, text string) []int {
	size := utf8.RuneCountInString(text)
	var hits []int
	for index := max(start, 0); index < start+length && index < size; index++ {
		hits = append(hits, index)
	}
	return hits
}

// subsequenceHits returns the rune indexes of text where the characters of query occur in order, ignoring case and spaces.
// It returns nil when they do not all occur.
func subsequenceHits(query string, text string) []int {
	var wanted []rune
	for _, r := range strings.ToLower(query) {
		if !unicode.IsSpace(r) {
			wanted = append(wanted, r)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	var hits []int
	next := 0
	for index, r := range []rune(strings.ToLower(text)) {
		if next < len(wanted) && r == wanted[next] {
			hits = append(hits, index)
			next++
		}
	}
	if next < len(wanted) {
		return nil
	}
	return hits
}
