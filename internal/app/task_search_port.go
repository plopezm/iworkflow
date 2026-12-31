package app

import (
	"context"
	"errors"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	tasksstate "iworkflow/internal/modules/tasks/presentation/state"
)

// errSearchUnavailable is the answer of a search window whose search was not composed.
var errSearchUnavailable = errors.New("the task search is not composed")

// taskSearchPort gives the search window of the tasks module its search. The window is composed before the search exists
// (the tasks module is built first), so the search is set afterwards, like the panels of the tasks.
type taskSearchPort struct {
	inner *taskSearch
}

var _ tasksinbound.TaskSearcher = (*taskSearchPort)(nil)

// Search answers the projects of the task for a query, mapped to the view models of the window.
func (p *taskSearchPort) Search(ctx context.Context, id tasksmodels.TaskID, query string) ([]tasksstate.SearchProject, error) {
	if p == nil || p.inner == nil {
		return nil, errSearchUnavailable
	}
	result, err := p.inner.Search(ctx, id, query)
	if err != nil {
		return nil, err
	}
	projects := make([]tasksstate.SearchProject, 0, len(result.Projects))
	for _, project := range result.Projects {
		projects = append(projects, searchProjectView(project))
	}
	return projects, nil
}

// Preview answers the lines around a line of a file of the task or of a related project.
func (p *taskSearchPort) Preview(ctx context.Context, id tasksmodels.TaskID, scope string, filePath string, line int, radius int) (tasksstate.SearchPreview, error) {
	if p == nil || p.inner == nil {
		return tasksstate.SearchPreview{}, errSearchUnavailable
	}
	preview, err := p.inner.Preview(ctx, id, scope, filePath, line, radius)
	if err != nil {
		return tasksstate.SearchPreview{}, err
	}
	lines := make([]tasksstate.SearchPreviewLine, 0, len(preview.Lines))
	for _, item := range preview.Lines {
		lines = append(lines, tasksstate.SearchPreviewLine{Number: item.Number, Text: item.Text, Current: item.Current})
	}
	return tasksstate.SearchPreview{Path: preview.Path, Total: preview.Total, Lines: lines}, nil
}

// searchProjectView copies what one project answered. The search of the project keeps its own rules; this only renames.
func searchProjectView(project TaskSearchProject) tasksstate.SearchProject {
	view := tasksstate.SearchProject{
		Name:             project.Name,
		Scope:            project.Scope,
		IsTask:           project.IsTask,
		FilesTruncated:   project.FilesTruncated,
		ContentTruncated: project.ContentTruncated,
		Indexing:         project.Indexing,
		NodeOffline:      project.NodeOffline,
		NodeNeedsUpdate:  project.NodeNeedsUpdate,
		TimedOut:         project.TimedOut,
		Failed:           project.Failed,
	}
	for _, file := range project.Files {
		view.Files = append(view.Files, tasksstate.SearchFile{Path: file.Path, Positions: file.Positions, InName: file.InName, URL: file.EditorURL})
	}
	for _, content := range project.Content {
		matches := make([]tasksstate.SearchMatch, 0, len(content.Matches))
		for _, match := range content.Matches {
			matches = append(matches, tasksstate.SearchMatch{Line: match.Line, Col: match.Col, Len: match.Len, Snippet: match.Snippet})
		}
		view.Content = append(view.Content, tasksstate.SearchContentFile{Path: content.Path, Total: content.Total, Matches: matches, URL: content.EditorURL})
	}
	for _, symbol := range project.Symbols {
		view.Symbols = append(view.Symbols, tasksstate.SearchSymbol{Name: symbol.Name, Kind: symbol.Kind, Path: symbol.Path, Line: symbol.Line, URL: symbol.EditorURL})
	}
	return view
}
