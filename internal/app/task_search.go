//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	projecttreeapp "iworkflow/internal/modules/project_tree/application"
	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// The search of a task spans its own worktree and its related projects (S4). The tasks module and the project_tree module
// never import each other, so this composition lives in the composition root and talks to them through the small ports below.

// Limits of the search window, so one query cannot flood it.
const (
	// maxSearchQuery is the longest query, in characters.
	maxSearchQuery int = 200
	// maxSearchProjects is the number of projects one search covers: the task and its related projects.
	maxSearchProjects int = 11
	// maxSearchSymbols is the number of symbols one search returns per project.
	maxSearchSymbols int = 50
	// maxPreviewRadius is the most lines a preview shows on each side of its line.
	maxPreviewRadius int = 30
	// defaultSearchTimeout bounds the answer of one project. A project that does not answer in time is reported as timed out.
	defaultSearchTimeout time.Duration = 15 * time.Second
)

var (
	errSearchQueryTooLong    = errors.New("la búsqueda es demasiado larga")
	errSearchScopeNotRelated = errors.New("el proyecto no es de la tarea ni de sus relacionados")
)

// TaskSearchProject is what one project of a task (its worktree or a related workspace) answered: its files, its content
// matches and its symbols, with the state flags the search window shows.
type TaskSearchProject struct {
	// Scope is the wire form of the project scope; IsTask tells the task's worktree from a related workspace.
	Scope  string
	Name   string
	IsTask bool

	Files          []TaskSearchFile
	FilesTruncated bool
	Content        []TaskSearchContent
	// ContentTruncated is set when files with matches beyond the limit were dropped.
	ContentTruncated bool
	Symbols          []TaskSearchSymbol

	// Indexing is set while the file index of the project is still being built, so Files may be incomplete.
	Indexing bool
	// NodeOffline is set when the node of the project cannot be reached. NodeNeedsUpdate is set when the node is an older build.
	NodeOffline     bool
	NodeNeedsUpdate bool
	// TimedOut is set when the project did not answer within the timeout.
	TimedOut bool
	// Failed is set for any other failure. Its text is logged, not returned: a search never shows internal details.
	Failed bool
}

// TaskSearchFile is a file whose path matched. Positions are the 0-based character indexes of the matched path characters.
type TaskSearchFile struct {
	Path      string
	Positions []int
	InName    bool
	// EditorURL is the fragment URL the file panel opens for this file.
	EditorURL string
}

// TaskSearchContent is a file whose content matched, with its matches.
type TaskSearchContent struct {
	Path      string
	Total     int
	Matches   []TaskSearchMatch
	EditorURL string
}

// TaskSearchMatch is one match of a content search: its 1-based line, its column, its length and the line it sits on.
type TaskSearchMatch struct {
	Line    int
	Col     int
	Len     int
	Snippet string
}

// TaskSearchSymbol is a declaration whose name matched.
type TaskSearchSymbol struct {
	Name      string
	Kind      string
	Path      string
	Line      int
	EditorURL string
}

// TaskSearchResult holds the projects of one search: the task first, then its related projects in their stored order.
type TaskSearchResult struct {
	Projects []TaskSearchProject
}

// TaskPreview is the text around a line of a file of the task or a related project.
type TaskPreview struct {
	Path  string
	Total int
	Lines []TaskPreviewLine
}

// TaskPreviewLine is one line of a preview. Current marks the line the preview was asked for.
type TaskPreviewLine struct {
	Number  int
	Text    string
	Current bool
}

// taskSearchTasks reads a task. *application.GetTask satisfies it.
type taskSearchTasks interface {
	Execute(ctx context.Context, id tasksmodels.TaskID) (tasksmodels.Task, error)
}

// taskSearchRelated lists the related projects of a task. *application.ListTaskRelatedProjects satisfies it.
type taskSearchRelated interface {
	ExecuteUpTo(ctx context.Context, id tasksmodels.TaskID, limit int) ([]tasksmodels.WorkspaceRef, error)
}

// taskSearchFiles searches the file names and the content of one project. *projecttreeapp.SearchEverywhere satisfies it.
type taskSearchFiles interface {
	Execute(ctx context.Context, scope projecttreemodels.ProjectScope, query string) (projecttreemodels.SearchEverywhereResult, error)
}

// taskSearchSymbols searches the declarations of one project. *projecttreeapp.SearchProjectSymbols satisfies it.
type taskSearchSymbols interface {
	Execute(ctx context.Context, scope projecttreemodels.ProjectScope, text string, limit int) ([]projecttreemodels.Symbol, error)
}

// taskSearchReader reads one file of a project, for the preview. *projecttreeapp.ReadProjectFile satisfies it.
type taskSearchReader interface {
	Execute(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) (projecttreemodels.ProjectFile, error)
}

var (
	_ taskSearchFiles   = (*projecttreeapp.SearchEverywhere)(nil)
	_ taskSearchSymbols = (*projecttreeapp.SearchProjectSymbols)(nil)
	_ taskSearchReader  = (*projecttreeapp.ReadProjectFile)(nil)
)

// taskSearchDeps are the ports the search composes. A zero Timeout selects defaultSearchTimeout.
type taskSearchDeps struct {
	Tasks   taskSearchTasks
	Related taskSearchRelated
	Files   taskSearchFiles
	Symbols taskSearchSymbols
	Reader  taskSearchReader
	Timeout time.Duration
}

// taskSearch answers the search of a task over its worktree and its related projects, and the previews of their files.
type taskSearch struct {
	tasks   taskSearchTasks
	related taskSearchRelated
	files   taskSearchFiles
	symbols taskSearchSymbols
	reader  taskSearchReader
	timeout time.Duration
}

func newTaskSearch(deps taskSearchDeps) *taskSearch {
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = defaultSearchTimeout
	}
	return &taskSearch{
		tasks:   deps.Tasks,
		related: deps.Related,
		files:   deps.Files,
		symbols: deps.Symbols,
		reader:  deps.Reader,
		timeout: timeout,
	}
}

// searchProject is one project of a search, resolved to its scope.
type searchProject struct {
	scope  projecttreemodels.ProjectScope
	name   string
	isTask bool
}

// Search looks for text in the worktree of the task and in its related projects. The projects are searched at the same
// time; a project that fails or times out is reported in its own group, and the others still answer. Only a task that cannot
// be read, a related list that cannot be read, or a query longer than maxSearchQuery makes the whole search fail.
func (s *taskSearch) Search(ctx context.Context, id tasksmodels.TaskID, text string) (TaskSearchResult, error) {
	query := strings.TrimSpace(text)
	if query == "" {
		return TaskSearchResult{}, nil
	}
	if utf8.RuneCountInString(query) > maxSearchQuery {
		return TaskSearchResult{}, errSearchQueryTooLong
	}
	task, err := s.tasks.Execute(ctx, id)
	if err != nil {
		return TaskSearchResult{}, err
	}
	refs, err := s.related.ExecuteUpTo(ctx, id, maxSearchProjects-1)
	if err != nil {
		return TaskSearchResult{}, err
	}
	projects := []searchProject{{scope: projecttreemodels.TaskScope(id.UUID()), name: task.Title, isTask: true}}
	unresolved := []TaskSearchProject{}
	for _, ref := range refs {
		workspaceID, parseErr := uuid.Parse(ref.ID)
		if parseErr != nil {
			slog.Warn("a related project has no valid identifier; it is left out of the search", "task_id", id.String())
			unresolved = append(unresolved, TaskSearchProject{Scope: ref.ID, Name: ref.Name, Failed: true})
			continue
		}
		projects = append(projects, searchProject{scope: projecttreemodels.WorkspaceScope(workspaceID), name: ref.Name})
	}

	groups := make([]TaskSearchProject, len(projects))
	var wg sync.WaitGroup
	for index := range projects {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			groups[index] = s.searchProject(ctx, id, projects[index], query)
		}(index)
	}
	wg.Wait()
	return TaskSearchResult{Projects: append(groups, unresolved...)}, nil
}

// searchProject searches one project within the timeout. The file and symbol searches each record their failure in the group.
func (s *taskSearch) searchProject(ctx context.Context, id tasksmodels.TaskID, project searchProject, query string) TaskSearchProject {
	projectCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	group := TaskSearchProject{Scope: project.scope.Wire(), Name: project.name, IsTask: project.isTask}

	found, err := s.files.Execute(projectCtx, project.scope, query)
	if err != nil {
		group.recordFailure(projectCtx, project, err)
	} else {
		group.Indexing = found.Indexing
		group.FilesTruncated = found.FilesTruncated
		group.ContentTruncated = found.ContentTruncated
		group.Files = fileHits(id, project, found.Files)
		group.Content = contentHits(id, project, found.Content)
	}

	symbols, err := s.symbols.Execute(projectCtx, project.scope, query, maxSearchSymbols)
	if err != nil {
		group.recordFailure(projectCtx, project, err)
	} else {
		group.Symbols = symbolHits(id, project, symbols)
	}
	return group
}

// recordFailure sets the flag that matches err. A deadline, of the project or of its node call, is a timeout: it is read
// before the offline state, so a node that is slow is never reported as offline (R3-002).
func (g *TaskSearchProject) recordFailure(projectCtx context.Context, project searchProject, err error) {
	switch {
	case errors.Is(projectCtx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		g.TimedOut = true
	case errors.Is(err, projecttreeerrors.NodeOffline()):
		g.NodeOffline = true
	case errors.Is(err, projecttreeerrors.NodeNeedsUpdate()):
		g.NodeNeedsUpdate = true
	default:
		slog.Warn("a project could not be searched", "project", project.scope.Wire(), "error", err)
		g.Failed = true
	}
}

func fileHits(id tasksmodels.TaskID, project searchProject, hits []projecttreemodels.FileHit) []TaskSearchFile {
	files := make([]TaskSearchFile, 0, len(hits))
	for _, hit := range hits {
		files = append(files, TaskSearchFile{
			Path:      hit.Path,
			Positions: hit.Positions,
			InName:    hit.InName,
			EditorURL: editorURL(id, project, hit.Path),
		})
	}
	return files
}

func contentHits(id tasksmodels.TaskID, project searchProject, files []projecttreemodels.ContentFile) []TaskSearchContent {
	contents := make([]TaskSearchContent, 0, len(files))
	for _, file := range files {
		matches := make([]TaskSearchMatch, 0, len(file.Matches))
		for _, match := range file.Matches {
			matches = append(matches, TaskSearchMatch{Line: match.Line, Col: match.Col, Len: match.Len, Snippet: match.Snippet})
		}
		contents = append(contents, TaskSearchContent{
			Path:      file.Path,
			Total:     file.Total,
			Matches:   matches,
			EditorURL: editorURL(id, project, file.Path),
		})
	}
	return contents
}

func symbolHits(id tasksmodels.TaskID, project searchProject, symbols []projecttreemodels.Symbol) []TaskSearchSymbol {
	out := make([]TaskSearchSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		out = append(out, TaskSearchSymbol{
			Name:      symbol.Name(),
			Kind:      string(symbol.Kind()),
			Path:      symbol.Path(),
			Line:      symbol.Line(),
			EditorURL: editorURL(id, project, symbol.Path()),
		})
	}
	return out
}

// editorURL is the fragment URL that opens a file of a project in the file panel of the task. A file of the task opens
// through the task's own editor; a file of a related workspace opens through the route guarded by the task's related projects.
func editorURL(id tasksmodels.TaskID, project searchProject, path string) string {
	values := url.Values{}
	values.Set("path", path)
	if project.isTask {
		values.Set("scope", id.String())
		return "/tasks/" + id.String() + "/file?" + values.Encode()
	}
	workspace := project.scope.ID().String()
	values.Set("scope", workspace)
	return "/tasks/" + id.String() + "/related/" + workspace + "/file?" + values.Encode()
}

// Preview returns the lines around line of a file of the task or of one of its related projects, at most radius lines on
// each side. The project must be the task's own worktree or one of its related workspaces: any other is refused before the
// file is read.
func (s *taskSearch) Preview(ctx context.Context, id tasksmodels.TaskID, scopeWire string, path string, line int, radius int) (TaskPreview, error) {
	scope, ok := projecttreemodels.ParseProjectScope(scopeWire)
	if !ok {
		return TaskPreview{}, errSearchScopeNotRelated
	}
	allowed, err := s.allowed(ctx, id, scope)
	if err != nil {
		return TaskPreview{}, err
	}
	if !allowed {
		return TaskPreview{}, errSearchScopeNotRelated
	}
	file, err := s.reader.Execute(ctx, scope, path)
	if err != nil {
		return TaskPreview{}, err
	}
	return previewOf(file, line, radius), nil
}

// allowed reports whether scope is the worktree of the task or one of its related workspaces.
func (s *taskSearch) allowed(ctx context.Context, id tasksmodels.TaskID, scope projecttreemodels.ProjectScope) (bool, error) {
	if scope.IsTask() {
		return scope.ID() == id.UUID(), nil
	}
	refs, err := s.related.ExecuteUpTo(ctx, id, maxSearchProjects-1)
	if err != nil {
		return false, fmt.Errorf("list the related projects: %w", err)
	}
	for _, ref := range refs {
		if ref.ID == scope.ID().String() {
			return true, nil
		}
	}
	return false, nil
}

// canOpenWorkspace reports whether the workspace is related to the task, so its files may be opened under the task.
func (s *taskSearch) canOpenWorkspace(ctx context.Context, id tasksmodels.TaskID, workspaceID uuid.UUID) (bool, error) {
	return s.allowed(ctx, id, projecttreemodels.WorkspaceScope(workspaceID))
}

// previewOf cuts the lines around line out of file. The radius is clamped to maxPreviewRadius, and the line numbers are
// 1-based. CRLF line endings are read as LF, so the preview does not show a stray carriage return.
func previewOf(file projecttreemodels.ProjectFile, line int, radius int) TaskPreview {
	radius = min(max(radius, 0), maxPreviewRadius)
	lines := strings.Split(strings.ReplaceAll(file.Content, "\r\n", "\n"), "\n")
	preview := TaskPreview{Path: file.Path, Total: len(lines)}
	if line < 1 {
		line = 1
	}
	from := max(1, line-radius)
	to := min(len(lines), line+radius)
	for number := from; number <= to; number++ {
		preview.Lines = append(preview.Lines, TaskPreviewLine{Number: number, Text: lines[number-1], Current: number == line})
	}
	return preview
}
