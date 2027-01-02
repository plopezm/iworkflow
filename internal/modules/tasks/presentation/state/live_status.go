package state

// TaskStatusPath is the address that answers the status badge of a task in the scope. A terminal task asks for it when
// the page stream reports an event of the task.
func TaskStatusPath(taskID string, scope string) string {
	return "/tasks/" + taskID + "/status?scope=" + scope
}

// TaskActionsPath is the address that answers the actions of a task in the scope. A terminal task asks for it when the
// page stream reports an event of the task.
func TaskActionsPath(taskID string, scope string) string {
	return "/tasks/" + taskID + "/actions?scope=" + scope
}

// StatusSlotID is the id of the element that holds the status badge of a task in the scope.
func StatusSlotID(scope string) string {
	return Scoped("task-status", scope)
}

// ActionsSlotID is the id of the element that holds the actions of a task in the scope.
func ActionsSlotID(scope string) string {
	return Scoped("task-actions", scope)
}

// LiveAttrs is the attribute set of a fragment that refreshes itself on the page stream, as the transcript of a chat
// does: each event of the task, or a reconnection of the stream, asks path and morphs the content of the element, so
// the element stays in the page and its focus and open panels survive. Every task refreshes, chat or terminal: the
// status and the actions live outside the transcript and the message box, so a morph of them never touches the text
// typed in either (the btw question and the message box are in the agent area). The terminal itself is never asked for.
// The fragment also asks for its state when it is processed (trigger "load"): the agent may report its events before
// the fragment listens to the stream (the page is processed after the stream opens, and the stream does not replay what
// it missed), so without that first request a settled agent would leave the fragment on its previous state until the
// next event. The marker data-live-refresh tells the morph hook (web/static/js/ui.js keepsOpenPanels) that the panels
// the user opened inside this element survive the refresh.
func LiveAttrs(view TaskDetailView, path string) map[string]string {
	return map[string]string{
		"data-live-refresh": "",
		"hx-get":            path,
		"hx-trigger":        "load, " + ActivityTrigger(view.Task.ID),
		"hx-target":         "this",
		"hx-sync":           "this:replace",
		"hx-swap":           "morph:innerHTML",
	}
}
