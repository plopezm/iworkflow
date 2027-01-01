package components_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// codeCell is the span of the code cell that holds text, with the new-file line the diff navigation reads from it.
var codeCell = regexp.MustCompile(`<span data-code-text="([^"]*)" data-code-filename="[^"]*" data-diff-new-line="(\d+)"`)

// newLines maps each code cell text of the rendered card to the new-file line it carries (S7: a removed line has none).
func newLines(t *testing.T, html string) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, match := range codeCell.FindAllStringSubmatch(html, -1) {
		found[match[1]] = match[2]
	}
	require.NotEmpty(t, found, "the code cells carry their new-file line")
	return found
}

// TestSplitCellsCarryTheirLineOfTheNewFile: the removed line has 0 (its number is the old one), the unchanged line is the same
// line on the new side and the added line is its own line.
func TestSplitCellsCarryTheirLineOfTheNewFile(t *testing.T) {
	t.Parallel()
	file := patchFile(t, modifyPatch)
	html := renderIn(t, i18n.En, components.DiffFileCard(file, cardView("", state.ViewSplit), true))
	lines := newLines(t, html)
	assert.Equal(t, "1", lines["one"], "the unchanged line one is line 1 of the new file")
	assert.Equal(t, "0", lines["two"], "the removed line two has no line of the new file")
	assert.Equal(t, "2", lines["TWO"], "the added line TWO is line 2 of the new file")
	assert.Equal(t, "3", lines["three"])
}

// TestUnifiedCellsCarryTheirLineOfTheNewFile: the same rule in the one-column view.
func TestUnifiedCellsCarryTheirLineOfTheNewFile(t *testing.T) {
	t.Parallel()
	file := patchFile(t, modifyPatch)
	html := renderIn(t, i18n.En, components.DiffFileCard(file, cardView("", state.ViewUnified), true))
	lines := newLines(t, html)
	assert.Equal(t, "1", lines["one"])
	assert.Equal(t, "0", lines["two"], "a removed line of the unified view has no new line either")
	assert.Equal(t, "2", lines["TWO"])
}

// TestEditableCardNamesItsFileAndTaskForNavigation: the card of a file that can be edited carries the path in the task, the
// task and the labels of the navigation; the lines of a file that cannot be edited carry none of them.
func TestEditableCardNamesItsFileAndTaskForNavigation(t *testing.T) {
	t.Parallel()
	file := patchFile(t, modifyPatch)
	view := state.DiffView{Scope: "", TaskID: "task-1", Layout: state.DiffLayout{Mode: state.ViewSplit}, CanEdit: true}
	html := renderIn(t, i18n.En, components.DiffFileCard(file, view, true))
	assert.Contains(t, html, `data-code-nav-path="src/a.rs"`)
	assert.Contains(t, html, `data-code-nav-task="task-1"`)
	assert.Contains(t, html, `data-code-nav-labels="{`, "the labels of the navigation are in the card")

	view.CanEdit = false
	plain := renderIn(t, i18n.En, components.DiffFileCard(file, view, true))
	assert.NotContains(t, plain, "data-code-nav-path", "without a worktree the lines have no navigation")
	assert.NotContains(t, plain, "data-code-nav-task")
}

// TestCodeCellsCanTakeTheFocusForTheKeyboard: the cell takes the focus without a tab stop (tabindex -1), so F12 acts on
// the word selected in it.
func TestCodeCellsCanTakeTheFocusForTheKeyboard(t *testing.T) {
	t.Parallel()
	file := patchFile(t, modifyPatch)
	html := renderIn(t, i18n.En, components.DiffFileCard(file, cardView("", state.ViewSplit), true))
	assert.Equal(t, 6, strings.Count(html, `tabindex="-1"`), "the six code cells of the split view with text (the context lines are on both sides), and no others")
}
