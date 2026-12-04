package pages_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/jira/presentation/pages"
	"iworkflow/internal/modules/jira/presentation/state"
)

func TestConvertPageRendersTheSharedProjectPicker(t *testing.T) {
	view := state.ConvertIssueView{
		Preparation: dto.ConversionPreparationDTO{
			Issue: dto.IssueDTO{Key: "A-1"},
			Workspaces: []dto.WorkspaceDTO{
				{ID: "w1", Name: "one", Path: "/a"},
				{ID: "w2", Name: "two", Path: "/b"},
				{ID: "w3", Name: "three", Path: "/c"},
			},
			RelatedProjectIDs:   []string{"w2"},
			ProjectIDs:          []string{"w3"},
			ProjectBaseBranches: map[string]string{"w3": "develop"},
		},
		PrimaryWorkspaceID: "w1",
	}
	var out bytes.Buffer
	require.NoError(t, pages.JiraConvertPage(view).Render(context.Background(), &out))
	html := out.String()

	assert.Contains(t, html, `data-project-picker`)
	assert.Contains(t, html, `name="project_id"`)
	assert.Contains(t, html, `name="related_project_id"`)
	assert.Regexp(t, `<input[^>]*value="w2"[^>]*data-project-mode="read"[^>]*checked`, html, "a related project is checked as read only")
	assert.Regexp(t, `<input[^>]*value="w3"[^>]*data-project-mode="edit"[^>]*checked`, html, "an editable project is checked as edit")
	assert.Contains(t, html, "base_branch=develop", "an editable project loads its stored base branch")
	assert.Contains(t, html, "slot=project")
	assert.NotRegexp(t, `<input[^>]*value="w1"[^>]*checked`, html, "the primary workspace is never a chosen project")
	assert.Regexp(t, `<option[^>]*value="w1"[^>]*selected`, html, "the primary workspace stays selected")
}
