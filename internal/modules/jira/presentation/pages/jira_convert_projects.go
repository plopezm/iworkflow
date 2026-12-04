package pages

import (
	"net/url"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/modules/jira/presentation/state"
)

// conversionProjectScope is the board scope of the branches request of an editable project on the conversion page. It
// must be a scope the branches endpoint accepts (lowercase letters and digits).
const conversionProjectScope = "jira"

// conversionProjectSlot is the slot value the branches endpoint uses for an editable project: its select posts under
// the project's own base branch field.
const conversionProjectSlot = "project"

// conversionPickerRows maps the workspaces of the conversion form to the rows of the shared project picker. The mode
// comes from the picks of the form, and the primary (the task's own workspace) is never a chosen project.
func conversionPickerRows(view state.ConvertIssueView) []shared.ProjectPickerRow {
	rows := make([]shared.ProjectPickerRow, 0, len(view.Preparation.Workspaces))
	for _, ws := range view.Preparation.Workspaces {
		primary := ws.ID == view.PrimaryWorkspaceID
		rows = append(rows, shared.ProjectPickerRow{
			ID:        ws.ID,
			Name:      ws.Name,
			Path:      ws.Path,
			Primary:   primary,
			Mode:      pickerMode(view, ws.ID, primary),
			BranchSrc: conversionBranchesSrc(ws.ID, view.Preparation.ProjectBaseBranches[ws.ID]),
		})
	}
	return rows
}

// pickerMode maps the mode of a workspace in the form to the mode of the picker row.
func pickerMode(view state.ConvertIssueView, workspaceID string, primary bool) shared.ProjectPickerMode {
	if primary {
		return shared.ProjectModeNone
	}
	switch view.ModeOf(workspaceID) {
	case state.ProjectModeEdit:
		return shared.ProjectModeEdit
	case state.ProjectModeRead:
		return shared.ProjectModeRead
	default:
		return shared.ProjectModeNone
	}
}

// conversionBranchesSrc is the address of the base branch select of an editable project, carrying the branch the form
// already has for it.
func conversionBranchesSrc(workspaceID string, baseBranch string) string {
	query := url.Values{}
	if baseBranch != "" {
		query.Set("base_branch", baseBranch)
	}
	query.Set("workspace_id", workspaceID)
	query.Set("scope", conversionProjectScope)
	query.Set("slot", conversionProjectSlot)
	return "/board/tasks/branches?" + query.Encode()
}
