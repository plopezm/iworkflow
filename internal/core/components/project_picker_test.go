package components_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
)

func renderPicker(t *testing.T, rows []components.ProjectPickerRow) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})
	var out strings.Builder
	require.NoError(t, components.ProjectPicker(rows).Render(ctx, &out))
	return out.String()
}

func TestProjectPickerRendersNothingWithoutAnotherWorkspace(t *testing.T) {
	t.Parallel()

	assert.Empty(t, renderPicker(t, nil))
	assert.Empty(t, renderPicker(t, []components.ProjectPickerRow{{ID: "own", Primary: true}}))
}

func TestProjectPickerListsEveryRowAndOnlyChosenOnesBelowTheButton(t *testing.T) {
	t.Parallel()
	body := renderPicker(t, []components.ProjectPickerRow{
		{ID: "own", Name: "app", Primary: true},
		{ID: "api", Name: "api", Mode: components.ProjectModeEdit, BranchSrc: "/branches/api"},
		{ID: "web", Name: "web", Mode: components.ProjectModeRead},
		{ID: "docs", Name: "docs"},
	})

	assert.Equal(t, 4, strings.Count(body, "data-related-row"), "the dialog lists every workspace, the primary hidden")
	assert.Equal(t, 2, strings.Count(body, "data-chosen-row"), "only the chosen projects are rows below the button")
	assert.Contains(t, body, "(2)", "the button shows how many are chosen")
	assert.Contains(t, body, `data-mode="edit"`)
	assert.Contains(t, body, `data-mode="read"`)
	assert.Equal(t, 1, strings.Count(body, "data-project-branch-slot"), "only the editable project has a base branch slot")
	assert.Contains(t, body, `data-project-branch-src="/branches/api"`)
}

// The slot of an editable project shows the loading line, and the script builds the same one for rows it adds.
func TestProjectPickerBranchSlotShowsTheLoadingLine(t *testing.T) {
	t.Parallel()
	body := renderPicker(t, []components.ProjectPickerRow{
		{ID: "own", Primary: true},
		{ID: "api", Name: "api", Mode: components.ProjectModeEdit, BranchSrc: "/branches/api"},
	})

	slot := body[strings.Index(body, "data-project-branch-slot"):]
	slot = slot[:strings.Index(slot, "</div>")]
	assert.Contains(t, slot, "Loading branches…")
	assert.Contains(t, slot, `class="muted row gap-2"`)
	assert.Contains(t, body, `data-loading-label="Loading branches…"`)
}

func TestProjectPickerMarksTheSegmentOfTheChosenMode(t *testing.T) {
	t.Parallel()
	body := renderPicker(t, []components.ProjectPickerRow{
		{ID: "own", Primary: true},
		{ID: "api", Name: "api", Mode: components.ProjectModeEdit},
	})

	row := body[strings.Index(body, `data-workspace-id="api" data-related-name`):]
	assert.Contains(t, row, `class="segment segment-selected"><input type="checkbox" name="project_id"`)
	assert.Contains(t, row, `class="segment"><input type="checkbox" name="related_project_id"`)
}
