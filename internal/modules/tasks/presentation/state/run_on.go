package state

import "net/url"

// The ids of the run-on selector, its notice and the workspace select of the create page; the scope is added by Scoped.
// The workspace select's id also marks the hidden workspace input that stands in for it while the select loads lazily,
// so the notice's include target resolves on its first load too.
const (
	RunOnSelectSlot     = "board-run-on"
	RunOnNoticeSlot     = "board-run-on-notice"
	WorkspaceSelectSlot = "board-workspace-select"
)

// The names of the fields the run-on notice reads. The run-on selector, the workspace select and its lazy placeholder
// are named with them, the notice handler reads them from its query (htmx sends the selectors by name), and the change
// filter below is built from them. Not every reader uses them yet: the workspace fields' hx-include in task_form.templ,
// the create-workspaces handler and the form DTO spell the names as literals, so a rename must update those too.
const (
	NodeField      = "node_id"
	WorkspaceField = "workspace_id"
)

// runOnChangeFilter is the htmx trigger of the notice: a change of the run-on selector or of the workspace select of its
// own form. It is written without spaces inside its literals, because htmx rebuilds the filter from its tokens.
const runOnChangeFilter = "change[event.target.form===this.closest('form')&&(event.target.name==='" + NodeField +
	"'||event.target.name==='" + WorkspaceField + "')] from:body"

// RunOnNotice is the state of the notice under the run-on selector: what an irelay node means for the task.
type RunOnNotice struct {
	Scope string
	// FixedWorkspace is the workspace the page fixes (the edit page); empty on the create page, whose workspace select
	// names it.
	FixedWorkspace string
	// Remote is true when an irelay node runs the task; this PC shows no notice.
	Remote bool
	// Dirty is true when the local repository of the workspace has uncommitted changes.
	Dirty bool
	// Load asks for the state once, when the notice first renders. A refreshed notice does not ask on load.
	Load bool
}

// RunOnNoticePath is the address of the notice refresh. The fixed workspace of the edit page goes in the path; the
// create page sends its workspace select with the request instead.
func RunOnNoticePath(scope string, fixedWorkspace string) string {
	query := url.Values{}
	query.Set("scope", scope)
	if fixedWorkspace != "" {
		query.Set("fixed_workspace_id", fixedWorkspace)
	}
	return "/board/tasks/run-on-notice?" + query.Encode()
}

// RunOnNoticeTrigger is the hx-trigger of the notice: a change of its selectors, and the first load when load is set.
func RunOnNoticeTrigger(load bool) string {
	if load {
		return "load, " + runOnChangeFilter
	}
	return runOnChangeFilter
}

// RunOnNoticeInclude names the selectors the refresh sends: the run-on selector, and the workspace select when the page
// has one (on the create page, its placeholder while the select loads).
func RunOnNoticeInclude(scope string) string {
	return "#" + Scoped(RunOnSelectSlot, scope) + ", #" + Scoped(WorkspaceSelectSlot, scope)
}
