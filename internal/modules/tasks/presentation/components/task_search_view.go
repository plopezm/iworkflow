package components

import (
	"context"
	"net/url"
	"strconv"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// TaskSearchReply is the answer of the results endpoint: the query and filter it answers, the scope of the window it is
// for, and its results or its error. The page drops an answer whose query is no longer typed.
type TaskSearchReply struct {
	TaskID  string
	Scope   string
	Query   string
	Results state.SearchResults
	Error   string
}

// TaskSearchPreviewReply is the answer of the preview endpoint: the key of the hit it shows, and its lines or its error.
type TaskSearchPreviewReply struct {
	TaskID  string
	Key     string
	Preview state.SearchPreview
	Error   string
}

// The kinds of the rows of a results list: the heading of a category, the heading of a project, and an option.
const (
	taskSearchRowCategory = "category"
	taskSearchRowProject  = "project"
	taskSearchRowOption   = "option"
)

// taskSearchRow is one line of the results list, ready for the template.
type taskSearchRow struct {
	Kind     string
	Text     string
	ID       string
	Item     state.SearchItem
	Selected bool
	Segments []state.SearchSegment
}

// taskSearchRows flattens the groups of a reply into the rows of the list. Options are numbered across the whole list, so each
// one has an id of its own, and the first option is the selected one.
func taskSearchRows(ctx context.Context, reply TaskSearchReply) []taskSearchRow {
	var rows []taskSearchRow
	index := 0
	for _, group := range reply.Results.Groups {
		rows = append(rows, taskSearchRow{Kind: taskSearchRowCategory, Text: taskSearchCategoryLabel(ctx, group.Category)})
		for _, project := range group.Projects {
			if project.Project != "" {
				rows = append(rows, taskSearchRow{Kind: taskSearchRowProject, Text: project.Project})
			}
			for _, item := range project.Items {
				rows = append(rows, taskSearchRow{
					Kind:     taskSearchRowOption,
					ID:       taskSearchOptionID(reply.Scope, index),
					Item:     item,
					Selected: index == 0,
					Segments: state.SearchSegments(item.Label, item.LabelHits),
				})
				index++
			}
		}
	}
	return rows
}

// TaskSearchPath is the address of the results of the window: the task and the scope of the window.
func TaskSearchPath(taskID string, scope string) string {
	values := url.Values{}
	if scope != "" {
		values.Set("scope", scope)
	}
	path := "/tasks/" + taskID + "/search"
	if encoded := values.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

// taskSearchID is the window of one page instance of a task.
func taskSearchID(view state.TaskDetailView) string {
	return state.Scoped("task-search", view.Scope)
}

func taskSearchResultsID(scope string) string {
	return state.Scoped("task-search-results", scope)
}

func taskSearchPreviewID(scope string) string {
	return state.Scoped("task-search-preview", scope)
}

func taskSearchListID(scope string) string {
	return state.Scoped("task-search-list", scope)
}

func taskSearchOptionID(scope string, index int) string {
	return state.Scoped("task-search-option", scope) + "-" + strconv.Itoa(index)
}

// taskSearchBool is the value of an ARIA state attribute.
func taskSearchBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// taskSearchLine is the number of a preview line as text.
func taskSearchLine(number int) string {
	return strconv.Itoa(number)
}
