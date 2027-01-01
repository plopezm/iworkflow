package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The editor of a task file navigates like the project editor (odd/tasks/code-navigation.md, T4): its long press and its
// Ctrl/Cmd+click read the text of the menu from the navigation labels, which the form that holds the textarea carries. Without
// them the menu shows empty items on the phone.
func TestTaskFileEditorCarriesTheNavigationLabels(t *testing.T) {
	t.Parallel()
	view := state.FileEditor{Scope: "sc1", TaskID: editTaskID, Path: "a.go", Content: "x", Digest: state.ContentDigest("x")}

	html := renderIn(t, i18n.En, components.TaskFileEditor(view))

	form := startTagOf(t, html, `id="`+view.FormID()+`"`)
	assert.Contains(t, form, `data-code-nav-labels="{`, "the form of the editor holds the labels of the navigation")
	assert.Contains(t, form, "Go to definition", "the labels are in the language of the request")
}

// On a phone the panel's editor has no keys for the history and the navigation: its buttons are the touch way back, so the form
// of the editor renders the navigation buttons (Back, Forward, Definition, References) that the project editor renders.
func TestTaskFileEditorRendersTheNavigationButtons(t *testing.T) {
	t.Parallel()
	view := state.FileEditor{Scope: "sc1", TaskID: editTaskID, Path: "a.go", Content: "x", Digest: state.ContentDigest("x")}

	html := renderIn(t, i18n.En, components.TaskFileEditor(view))

	for _, action := range []string{"back", "forward", "definition", "references"} {
		assert.Contains(t, html, `data-code-nav-action="`+action+`"`, "the editor of a task file has the %s button", action)
	}
}

// The buttons of the navigation sit beside the ones the editor always had: Save still submits the form, and Cancel still closes
// the editor, so the toolbar of the panel keeps its behaviour.
func TestTaskFileEditorKeepsSaveAndCancel(t *testing.T) {
	t.Parallel()
	view := state.FileEditor{Scope: "sc1", TaskID: editTaskID, Path: "a.go", Content: "x", Digest: state.ContentDigest("x")}

	html := renderIn(t, i18n.En, components.TaskFileEditor(view))

	assert.Contains(t, html, `<button type="submit" class="btn-primary">Save</button>`)
	assert.Contains(t, html, `hx-get="`+view.ClosePath()+`"`, "Cancel closes the editor")
}
