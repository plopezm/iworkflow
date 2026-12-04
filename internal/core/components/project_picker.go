package components

import (
	"context"
	"strconv"
)

// ProjectPickerMode is how a task uses a project the picker lists.
type ProjectPickerMode string

const (
	// ProjectModeNone leaves the project out of the task.
	ProjectModeNone ProjectPickerMode = ""
	// ProjectModeRead relates the project: the agent reads it and @ completes its files.
	ProjectModeRead ProjectPickerMode = "read"
	// ProjectModeEdit makes the project an editable project of the task, on its own base branch.
	ProjectModeEdit ProjectPickerMode = "edit"
)

// ProjectPickerRow is one workspace of the project picker. The primary is listed too, hidden: the script shows its row
// again when another workspace becomes the primary. BranchSrc is the address that loads the base branch select of the
// workspace when it is an editable project.
type ProjectPickerRow struct {
	ID        string
	Name      string
	Path      string
	Primary   bool
	Mode      ProjectPickerMode
	BranchSrc string
}

// hasOtherProjects reports whether the picker lists a workspace other than the primary.
func hasOtherProjects(rows []ProjectPickerRow) bool {
	for _, row := range rows {
		if !row.Primary {
			return true
		}
	}
	return false
}

// chosenCount is how many rows are in the task (read or edit).
func chosenCount(rows []ProjectPickerRow) int {
	count := 0
	for _, row := range rows {
		if row.Mode != ProjectModeNone {
			count++
		}
	}
	return count
}

// modeLabel is the badge text of a project mode.
func modeLabel(ctx context.Context, mode ProjectPickerMode) string {
	if mode == ProjectModeEdit {
		return msgEditMode.T(ctx)
	}
	return msgReadOnlyMode.T(ctx)
}

// pickCountText is the count shown next to the picker button: empty when nothing is chosen.
func pickCountText(chosen int) string {
	if chosen == 0 {
		return ""
	}
	return "(" + strconv.Itoa(chosen) + ")"
}
