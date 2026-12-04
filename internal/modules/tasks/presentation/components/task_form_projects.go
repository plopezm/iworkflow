package components

import (
	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Texts of the project block of the create page: the primary card, the picker that adds projects and the rows of the
// chosen ones. Each one has the languages the related projects texts have.
var (
	msgPrimaryProject = i18n.Msg{En: "Main project", Es: "Proyecto principal", Zh: "主项目", De: "Hauptprojekt", Fr: "Projet principal"}
	msgBaseBranchOf   = i18n.Msg{En: "Base branch of {name}", Es: "Rama base de {name}", Zh: "{name} 的基础分支", De: "Basis-Branch von {name}", Fr: "Branche de base de {name}"}
)

// pickerRows maps the picks of a form to the rows of the shared picker; an editable project loads its base branch from
// the branches endpoint, with its stored branch kept selected.
func pickerRows(scope string, picks []state.ProjectPick) []shared.ProjectPickerRow {
	rows := make([]shared.ProjectPickerRow, 0, len(picks))
	for _, pick := range picks {
		rows = append(rows, shared.ProjectPickerRow{
			ID:        pick.ID,
			Name:      pick.Name,
			Path:      pick.Path,
			Primary:   pick.Primary,
			Mode:      pickerMode(pick.Mode),
			BranchSrc: state.ProjectBranchesPathFrom(pick.ID, scope, pick.BaseBranch),
		})
	}
	return rows
}

// pickerMode maps the mode of a pick to the mode of the shared picker, value by value, so a rename on either side is a
// compile error instead of a wrong badge.
func pickerMode(mode state.ProjectMode) shared.ProjectPickerMode {
	switch mode {
	case state.ProjectModeEdit:
		return shared.ProjectModeEdit
	case state.ProjectModeRead:
		return shared.ProjectModeRead
	case state.ProjectModeNone:
		return shared.ProjectModeNone
	default:
		return shared.ProjectModeNone
	}
}
