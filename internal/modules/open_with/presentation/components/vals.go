package components

import (
	"encoding/json"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/open_with/presentation/state"
)

// launchChoice is the attribute set of a launch button. With several editable projects the request includes the
// project choice; with one project there is none and the markup stays as it was.
func launchChoice(view state.DialogView) templ.Attributes {
	if len(view.Projects) == 0 {
		return templ.Attributes{}
	}
	return templ.Attributes{"hx-include": "#" + state.ProjectSelectID(view.Scope)}
}

// pickerVals is the hx-vals of a picker request: the folder to list and the filter to apply.
func pickerVals(dir string, filter string) string {
	return jsonVals(map[string]string{"dir": dir, "filter": filter})
}

// dirVals is the hx-vals of the filter request: only the folder, so the text typed in the filter is not overridden.
func dirVals(dir string) string {
	return jsonVals(map[string]string{"dir": dir})
}

// chooseVals is the hx-vals of the request that picks a file.
func chooseVals(file string) string {
	return jsonVals(map[string]string{"file": file})
}

func jsonVals(values map[string]string) string {
	encoded, err := json.Marshal(values)
	if err != nil {
		return "{}" // a map of strings always encodes; kept to never emit an invalid attribute
	}
	return string(encoded)
}
