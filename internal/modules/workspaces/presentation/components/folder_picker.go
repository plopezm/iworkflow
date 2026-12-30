package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/core/folderpicker"
)

// FolderTarget is the folder picker of the workspace registration and edit forms: it browses the server and fills the path
// field of the form. The picker itself is shared (see internal/core/folderpicker); this names its route and field.
var FolderTarget = folderpicker.Target{
	Base:      "/workspaces/directories",
	Container: "workspace-picker",
	Entries:   "picker-entries",
	Input:     "path",
	Field: func(value string, oob bool) templ.Component {
		return PathInput(value, oob)
	},
}
