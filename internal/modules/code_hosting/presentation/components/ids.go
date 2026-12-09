// Package components holds the templ components of the code_hosting module. They render the props
// they receive and contain no logic: the state package builds the props, and every text in them is
// already translated.
package components

import "net/url"

// Route roots of the module. The templates post and get to these paths, and the handlers mount them.
const (
	settingsRoot = "/code-host/settings/"
	tasksRoot    = "/code-host/tasks/"
)

// SettingsPath is the endpoint that saves the settings of a provider (POST).
func SettingsPath(provider string) string {
	return settingsRoot + url.PathEscape(provider)
}

// SettingsTestPath is the endpoint that tests the saved connection of a provider (POST).
func SettingsTestPath(provider string) string {
	return SettingsPath(provider) + "/test"
}

// SettingsCardID is the root of the settings card of a provider. Saving swaps it.
func SettingsCardID(provider string) string {
	return "code-host-settings-" + provider
}

// TestResultID is the slot where the connection test writes its answer.
func TestResultID(provider string) string {
	return "code-host-test-" + provider
}

// withWorkspace adds the repository of a multi-project task to an endpoint of the panel. An empty workspaceID is the
// primary repository of the task and leaves the path as it was.
func withWorkspace(path string, workspaceID string) string {
	if workspaceID == "" {
		return path
	}
	return path + "?workspace=" + url.QueryEscape(workspaceID)
}

// MergeRequestPath is the endpoint of the merge request panel of a task, for the primary repository or, with a
// workspaceID, for one project of a multi-project task: GET reads it and POST creates the request.
func MergeRequestPath(taskID string, workspaceID string) string {
	return withWorkspace(tasksRoot+url.PathEscape(taskID)+"/merge-request", workspaceID)
}

// MergeRequestConfirmPath is MergeRequestPath asking to confirm a merge (GET).
func MergeRequestConfirmPath(taskID string, workspaceID string) string {
	path := tasksRoot + url.PathEscape(taskID) + "/merge-request?confirm=1"
	if workspaceID == "" {
		return path
	}
	return path + "&workspace=" + url.QueryEscape(workspaceID)
}

// MergePath is the endpoint that merges the open request of a task, or of one of its projects (POST).
func MergePath(taskID string, workspaceID string) string {
	return withWorkspace(tasksRoot+url.PathEscape(taskID)+"/merge", workspaceID)
}

// PushPath is the endpoint that publishes the branch of a task, or of one of its projects, to origin (POST).
func PushPath(taskID string, workspaceID string) string {
	return withWorkspace(tasksRoot+url.PathEscape(taskID)+"/push", workspaceID)
}

// PanelKey identifies one panel in the page: the task, plus the project when the task has several.
func PanelKey(taskID string, workspaceID string) string {
	if workspaceID == "" {
		return taskID
	}
	return taskID + "-" + workspaceID
}

// MergeRequestPanelID is the root of the panel of a task or of one of its projects. Every action swaps it.
func MergeRequestPanelID(taskID string, workspaceID string) string {
	return "code-host-mr-" + PanelKey(taskID, workspaceID)
}
