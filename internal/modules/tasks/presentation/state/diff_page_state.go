package state

import (
	"net/url"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// regionName is the element of the diff view that the controls swap: the whole view, toolbar included.
const regionName = "diff-view"

// DiffLayout is the screen state of the diff view. It is carried by the address of the view, so a swap and a reload
// keep it, and no server-side session is needed.
type DiffLayout struct {
	Mode ViewMode
	// TreeOpen says whether the tree of the changed files is shown.
	TreeOpen bool
	// Collapsed says whether the cards start folded.
	Collapsed bool
	// Project is the workspace ID of the repository the view shows. Empty is the primary repository; a single-project
	// task has no other.
	Project string
}

// DefaultDiffLayout is the layout of a diff that nobody has changed: unified, tree open, cards expanded.
func DefaultDiffLayout() DiffLayout {
	return DiffLayout{Mode: ViewUnified, TreeOpen: true}
}

// ParseDiffLayout reads the layout of a query: view (split or unified), tree ("0" hides the tree), fold
// ("collapsed" folds the cards) and project (the repository of a multi-project task). Anything else keeps the default.
func ParseDiffLayout(query url.Values) DiffLayout {
	return DiffLayout{
		Mode:      ParseViewMode(query.Get("view")),
		TreeOpen:  query.Get("tree") != "0",
		Collapsed: query.Get("fold") == "collapsed",
		Project:   query.Get("project"),
	}
}

// WithMode is the layout with another mode.
func (l DiffLayout) WithMode(mode ViewMode) DiffLayout {
	l.Mode = mode
	return l
}

// WithTree is the layout with the tree shown or hidden.
func (l DiffLayout) WithTree(open bool) DiffLayout {
	l.TreeOpen = open
	return l
}

// WithCollapsed is the layout with the cards folded or expanded.
func (l DiffLayout) WithCollapsed(collapsed bool) DiffLayout {
	l.Collapsed = collapsed
	return l
}

// WithProject is the layout with the repository of the project shown.
func (l DiffLayout) WithProject(project string) DiffLayout {
	l.Project = project
	return l
}

// query encodes the layout as the values of the address of the view. The project is only encoded when one is set.
func (l DiffLayout) query() url.Values {
	tree := "0"
	if l.TreeOpen {
		tree = "1"
	}
	fold := "expanded"
	if l.Collapsed {
		fold = "collapsed"
	}
	values := url.Values{"view": {string(l.Mode)}, "tree": {tree}, "fold": {fold}}
	if l.Project != "" {
		values.Set("project", l.Project)
	}
	return values
}

// DiffView is what the diff view shows: the diff of the task, its parsed files and tree, the layout the controls
// start from and the screen state of its printable report. Scope is the page instance (see Scoped).
type DiffView struct {
	Scope  string
	TaskID string
	// Title is the title of the task, the report opens with it. Empty when the task cannot be read, and then the
	// report says its own name instead.
	Title  string
	Diff   dto.TaskDiffDTO
	Files  []FileDiff
	Tree   []TreeNode
	Layout DiffLayout
	// Report is the screen state of the printable diff report of the task: what was asked for and the phase it
	// holds. A task that has no report open answers the idle phase.
	Report DiffReport
	// CanEdit is true while the task has its worktree: the files of the diff can be edited then.
	CanEdit bool
	// Failure is why the diff cannot be shown, in the request language. The controls stay, so the layout can be asked
	// again; the body is replaced by the message.
	Failure string
	// Projects are the repositories of a multi-project task, primary first. A single-project task has none, and then
	// the view has no tabs.
	Projects []DiffProject
	// Folder is the folder of the repository the diff belongs to inside the container of a multi-project task. It is
	// empty for a single-project task, whose paths are the paths of its worktree.
	Folder string
}

// NewDiffView parses the patch of the diff and builds its tree.
func NewDiffView(scope string, taskID string, diff dto.TaskDiffDTO, layout DiffLayout) DiffView {
	files := ParsePatch(diff.Patch)
	return DiffView{Scope: scope, TaskID: taskID, Diff: diff, Files: files, Tree: BuildTree(files), Layout: layout}
}

// ReportPhase returns the screen phase of the printable report of the task: none open, the plain one, or the one
// that waits for the agent.
func (v DiffView) ReportPhase() ReportPhase {
	return v.Report.Phase()
}

// DiffViewPath is the address of the view of the task in another layout. It carries the scope of the instance, so
// the answer swaps the view that asked.
func DiffViewPath(view DiffView, layout DiffLayout) string {
	values := layout.query()
	if view.Scope != "" {
		values.Set("scope", view.Scope)
	}
	return "/tasks/" + view.TaskID + "/diff/view?" + values.Encode()
}

// DiffReportPath is the address that answers a report action of the task (plain, explained, close), carrying the
// instance scope and the layout of the view, so closing the report gives the view back the way it was.
func DiffReportPath(taskID string, scope string, action string, layout DiffLayout) string {
	values := layout.query()
	values.Set("action", action)
	if scope != "" {
		values.Set("scope", scope)
	}
	return "/tasks/" + taskID + "/diff/report?" + values.Encode()
}

// DiffReportPollPath is the address that asks again for the progress of the explanation of the report.
func DiffReportPollPath(taskID string, scope string, layout DiffLayout) string {
	return DiffReportPath(taskID, scope, "poll", layout)
}

// DiffViewRegionID is the id of the element the controls swap for one instance of the view.
func DiffViewRegionID(scope string) string {
	return Scoped(regionName, scope)
}
