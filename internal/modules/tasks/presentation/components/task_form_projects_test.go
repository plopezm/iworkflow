package components_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// sectionFrom is the part of the body that starts at the marker and ends at the closing tag, or at the end of the body.
func sectionFrom(t *testing.T, body string, marker string, closing string) string {
	t.Helper()
	start := strings.Index(body, marker)
	require.GreaterOrEqual(t, start, 0, "%s is rendered", marker)
	end := strings.Index(body[start:], closing)
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end+len(closing)]
}

// divTag matches an opening or a closing div tag, so the boundaries of a row follow its nesting.
var divTag = regexp.MustCompile(`<(/?)div[\s>]`)

// pickerRowOf returns the markup of the picker row of one workspace: from the opening tag of its div to the matching
// closing tag, nested divs (the mode segments) included. It holds that row's checkboxes and nothing of the next row.
func pickerRowOf(t *testing.T, body string, workspaceID string) string {
	t.Helper()
	marker := `data-related-row data-workspace-id="` + workspaceID + `"`
	at := strings.Index(body, marker)
	require.GreaterOrEqual(t, at, 0, "the picker row of %s is rendered", workspaceID)
	start := strings.LastIndex(body[:at], "<div")
	require.GreaterOrEqual(t, start, 0, "the picker row of %s opens with a div", workspaceID)
	depth := 0
	for _, match := range divTag.FindAllStringSubmatchIndex(body[start:], -1) {
		if body[start+match[2]:start+match[3]] == "/" {
			depth--
		} else {
			depth++
		}
		if depth == 0 {
			return body[start : start+match[1]]
		}
	}
	require.FailNow(t, "the picker row of %s is not closed", workspaceID)
	return ""
}

// The helper returns the whole row, from its div to the matching closing div, and only that row.
func TestPickerRowOfReturnsOnlyItsOwnRow(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	last := pickerRowOf(t, body, "web-id")
	assert.Equal(t, 1, strings.Count(last, "data-related-row"), "the last row does not take in the dialog after it")
	assert.NotContains(t, last, "data-related-empty")
	assert.True(t, strings.HasPrefix(last, "<div"), "the row starts at its opening tag")
	assert.True(t, strings.HasSuffix(last, "</div>"), "the row ends at its closing tag")
	assert.NotContains(t, pickerRowOf(t, body, "api-id"), "web-id", "a row does not take in the next one")
}

// chosenRowOf is the row of a chosen project in the form: the list item with the mode it has.
func chosenRowOf(t *testing.T, body string, workspaceID string) string {
	t.Helper()
	return sectionFrom(t, body, `data-chosen-row data-workspace-id="`+workspaceID+`"`, "</li>")
}

// modeCheckbox is the opening tag of the checkbox of one mode of a workspace in the picker.
func modeCheckbox(t *testing.T, body string, mode string, workspaceID string) string {
	t.Helper()
	row := pickerRowOf(t, body, workspaceID)
	marker := `data-project-mode="` + mode + `"`
	at := strings.Index(row, marker)
	require.GreaterOrEqual(t, at, 0, "the %s checkbox of %s is rendered", mode, workspaceID)
	open := strings.LastIndex(row[:at], "<input")
	return row[open : at+strings.Index(row[at:], ">")]
}

// twoWorkspaces is a create form of the primary app with two other workspaces, api and web, and the given choices.
func twoWorkspaces(related []string, editable []string) state.CreateForm {
	workspaces := []dto.WorkspaceOptionDTO{
		{ID: "own-id", Name: "app", Path: "/repos/app", BaseBranch: "main"},
		{ID: "api-id", Name: "api", Path: "/repos/api", BaseBranch: "main"},
		{ID: "web-id", Name: "web", Path: "/repos/web", BaseBranch: "main"},
	}
	return state.CreateForm{
		Scope:           "s1",
		WorkspaceID:     "own-id",
		Workspaces:      workspaces,
		RelatedProjects: state.RelatedProjectChoices(workspaces, "own-id", related),
		Projects:        state.ProjectChoices(workspaces, "own-id", editable),
	}
}

// The primary card is fixed: it names the main project, its select and its own base branch.
func TestPrimaryCardNamesTheMainProjectAndItsBaseBranch(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	card := sectionFrom(t, body, `data-primary-project`, "</section>")
	assert.Contains(t, card, `<span class="text-sm font-medium text-fg">Main project</span>`)
	assert.Contains(t, card, `name="workspace_id"`)
	assert.Contains(t, card, "Base branch of app", "the base branch of the primary is labelled with its name")
	assert.NotContains(t, card, "data-project-picker", "the picker is not part of the primary card")
}

func TestPrimaryCardIsLocalised(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.Es, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	assert.Contains(t, body, "Proyecto principal")
	assert.Contains(t, body, "Rama base de app")
}

// The picker is one button with a filter, not a list of every workspace: the dialog opens from it.
func TestProjectPickerIsOneAddProjectsButtonWithAFilteredDialog(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	assert.Equal(t, 1, strings.Count(body, "data-related-open"), "one button opens the picker")
	assert.Contains(t, body, `<span>Add projects</span>`)
	assert.Contains(t, body, `data-related-filter`, "the picker filters the projects by name or path")
	assert.Contains(t, body, `data-project-picker`)
}

// The dialog lists every workspace, each with its two modes; the primary's row is hidden (it is the primary card).
func TestProjectPickerListsEveryOtherWorkspaceWithItsTwoModes(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	assert.Contains(t, pickerRowOf(t, body, "own-id"), "hidden", "the primary has a row, hidden: it is the primary card")
	assert.Contains(t, modeCheckbox(t, body, "read", "api-id"), `name="related_project_id" value="api-id"`,
		"read only is the related projects checkbox, so @ keeps completing its files")
	assert.Contains(t, modeCheckbox(t, body, "edit", "api-id"), `name="project_id" value="api-id"`,
		"edit is the editable projects checkbox the server reads")
	assert.NotContains(t, body, "data-project-mark", "the mode segments choose the workspace: there is no separate mark")
}

// A picker row is one line: the name and the path (truncated, with the full text as tooltip) on the left, and the two
// modes as a segmented toggle on the right, each mode a checkbox that covers its segment.
func TestProjectPickerRowIsOneLineWithTheModeSegmentsOnTheRight(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	row := pickerRowOf(t, body, "api-id")
	assert.Contains(t, row, `class="row min-h-9 items-center gap-3`, "the row is a single flex line")
	assert.Contains(t, row, `class="min-w-0 flex-1 truncate" title="api /repos/api"`, "the path is truncated with the full text as tooltip")
	assert.Contains(t, row, `class="segmented picker-mode shrink-0" role="group" aria-label="api"`)
	assert.Equal(t, 2, strings.Count(row, `<label class="segment`), "two segments: Solo lectura and Editar")
	assert.Less(t, strings.Index(row, "truncate"), strings.Index(row, "picker-mode"), "the segments sit on the right of the name")
	assert.Contains(t, row, "Read only")
	assert.Contains(t, row, "Edit")
}

// The segment of the mode a workspace has is marked selected when the form renders, so the row shows it before the script.
func TestProjectPickerRowMarksTheSegmentOfItsMode(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces([]string{"api-id"}, nil)))

	row := pickerRowOf(t, body, "api-id")
	assert.Equal(t, 1, strings.Count(row, "segment-selected"), "only the segment of the chosen mode is selected")
	read := modeCheckbox(t, body, "read", "api-id")
	assert.Contains(t, read, "checked")
	assert.NotContains(t, modeCheckbox(t, body, "edit", "api-id"), "checked")
	other := pickerRowOf(t, body, "web-id")
	assert.NotContains(t, other, "segment-selected", "an unchosen workspace has no selected segment")
}

// Only the chosen projects appear below the button: name, mode badge and remove button; nothing for the others.
func TestChosenProjectsAreCompactRowsOnlyForTheChosenOnes(t *testing.T) {
	t.Parallel()
	form := twoWorkspaces([]string{"api-id"}, nil)

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(form))

	row := chosenRowOf(t, body, "api-id")
	assert.Contains(t, row, `data-mode="read"`)
	assert.Contains(t, row, "Read only", "the mode badge says the mode in words")
	assert.Contains(t, row, "data-project-remove", "a chosen project can be removed from the form")
	assert.Contains(t, row, "api", "the row names the project")
	assert.NotContains(t, row, "data-project-branch-slot", "a read-only project has no base branch")
	assert.NotContains(t, body, `data-chosen-row data-workspace-id="web-id"`, "an unchosen project has no row in the form")
	assert.Equal(t, 1, strings.Count(body, "data-chosen-row"), "the form lists only the chosen projects")
}

// An editable chosen project has its base branch inside its row, loaded from the branches endpoint of that project.
func TestEditableChosenRowHasItsOwnBaseBranchSlotInsideTheRow(t *testing.T) {
	t.Parallel()
	form := twoWorkspaces([]string{"api-id"}, []string{"api-id"})

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(form))

	row := chosenRowOf(t, body, "api-id")
	assert.Contains(t, row, `data-mode="edit"`)
	assert.Contains(t, row, "Edit")
	assert.Contains(t, row, `data-project-branch-src="/board/tasks/branches?`)
	assert.Contains(t, row, "workspace_id=api-id")
	assert.Contains(t, row, "slot=project")
	assert.NotContains(t, modeCheckbox(t, body, "read", "api-id"), "checked", "a project has one mode, edit wins over read")
	assert.Contains(t, modeCheckbox(t, body, "edit", "api-id"), "checked")
}

// A workspace nobody chose has both mode checkboxes unchecked, so the form submits nothing for it.
func TestProjectPickerRowsStartUncheckedWhenNotChosen(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, nil)))

	for _, id := range []string{"api-id", "web-id"} {
		assert.NotContains(t, modeCheckbox(t, body, "read", id), "checked", id)
		assert.NotContains(t, modeCheckbox(t, body, "edit", id), "checked", id)
	}
	assert.NotContains(t, body, `data-chosen-row`, "no project is chosen, so the form lists none")
}

// The primary's row is hidden and its checkboxes are unchecked: the primary is the primary card, never a choice.
func TestProjectPickerPrimaryRowIsHiddenAndUnchecked(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces([]string{"own-id"}, []string{"own-id"})))

	row := pickerRowOf(t, body, "own-id")
	assert.Contains(t, row, "hidden")
	assert.NotContains(t, modeCheckbox(t, body, "read", "own-id"), "checked")
	assert.NotContains(t, modeCheckbox(t, body, "edit", "own-id"), "checked")
	assert.NotContains(t, body, `data-chosen-row data-workspace-id="own-id"`, "the primary is never a chosen row")
}

// The base branch slot exists only for an editable project: one slot in edit mode, none for a read-only project.
func TestProjectPickerBranchSlotOnlyForEditableProjects(t *testing.T) {
	t.Parallel()

	readOnly := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces([]string{"api-id"}, nil)))
	edit := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, []string{"api-id"})))

	assert.Equal(t, 0, strings.Count(readOnly, "data-project-branch-slot"), "a read-only project has no base branch slot")
	assert.Equal(t, 1, strings.Count(edit, "data-project-branch-slot"), "an editable project has exactly one base branch slot")
	assert.Equal(t, 0, strings.Count(pickerRowOf(t, edit, "api-id"), "data-project-branch-slot"), "the picker row never holds the slot")
}

// While its branches load, the slot of an editable project shows the loading line instead of staying empty.
func TestProjectPickerBranchSlotShowsALoadingLine(t *testing.T) {
	t.Parallel()

	edit := renderRelatedIn(t, i18n.En, components.WorkspaceFields(twoWorkspaces(nil, []string{"api-id"})))

	slot := edit[strings.Index(edit, "data-project-branch-slot"):]
	slot = slot[:strings.Index(slot, "</div>")]
	assert.Contains(t, slot, "Loading branches…")
	assert.Contains(t, edit, `data-loading-label="Loading branches…"`, "the script builds the same line for rows it adds")
}

func TestProjectPickerIsNotRenderedWithoutAnotherWorkspace(t *testing.T) {
	t.Parallel()
	form := state.CreateForm{Scope: "s1", WorkspaceID: "own-id", Workspaces: []dto.WorkspaceOptionDTO{{ID: "own-id", Name: "app"}}}

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(form))

	assert.NotContains(t, body, "data-project-picker")
	assert.NotContains(t, body, "Add projects")
	assert.NotContains(t, body, "data-related-open")
}

func TestProjectPickerIsLocalised(t *testing.T) {
	t.Parallel()
	form := twoWorkspaces([]string{"api-id"}, nil)

	body := renderRelatedIn(t, i18n.Es, components.WorkspaceFields(form))

	assert.Contains(t, body, "Añadir proyectos")
	assert.Contains(t, body, "Solo lectura")
	assert.Contains(t, body, "Editar")
	assert.Contains(t, body, "Rama base de app")
}

func TestBranchSelectFieldNamesTheSelectAsGiven(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.BranchSelectField(
		"board-project-branch-api-id-s1", dto.ProjectBaseBranchPrefix+"api-id", state.BranchChoices(nil, ""), "", "main"))

	assert.Contains(t, body, `name="project_base_branch_api-id"`)
	assert.NotContains(t, body, `name="base_branch"`)
	assert.Contains(t, body, `id="board-project-branch-api-id-s1"`)
}

func TestBranchSelectOfUsesTheLabelGiven(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.BranchSelectOf(
		"board-project-branch-api-id-s1", "base_branch", "Base branch of api", state.BranchChoices(nil, ""), "", "main"))

	assert.Contains(t, body, "Base branch of api")
}

// The refresh of the workspace fields sends what the picker holds, so a morph keeps the chosen projects and branches.
func TestWorkspaceFieldsRefreshSendsTheBaseBranchOfEachEditableProject(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(state.CreateForm{Scope: "s1", WorkspaceID: "own-id"}))

	assert.Contains(t, hxInclude(t, body), "project_base_branch_", "the refresh includes the per-project base branch selects")
	assert.Contains(t, hxInclude(t, body), "project_id", "the refresh keeps sending the checked projects")
}

// Rule: the edit page of a backlog task has no editable projects (S7): a project cannot change after creation.
func TestEditFieldsDoNotRenderTheEditableProjects(t *testing.T) {
	t.Parallel()
	form := state.EditForm{
		Scope:           "s1",
		TaskID:          "t1",
		WorkspaceID:     "own-id",
		RelatedProjects: []state.RelatedProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api"}},
	}

	body := renderRelatedIn(t, i18n.En, components.TaskEditFields(form))

	assert.NotContains(t, body, "data-project-picker")
	assert.NotContains(t, body, "data-editable-projects")
	assert.NotContains(t, body, `name="project_id"`)
	assert.NotContains(t, body, `project_base_branch_`)
}

// hxInclude is the value of the hx-include attribute of the first element that carries one in the body.
func hxInclude(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `hx-include="`)
	require.GreaterOrEqual(t, start, 0, "the refresh of the workspace fields has an hx-include")
	start += len(`hx-include="`)
	return body[start : start+strings.Index(body[start:], `"`)]
}
