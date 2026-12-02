package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

func TestEditableProjectsPromptIsEmptyWithoutProjects(t *testing.T) {
	t.Parallel()
	assert.Empty(t, models.EditableProjectsPrompt(nil))
	assert.Empty(t, models.EditableProjectsPrompt([]models.EditableProject{}))
}

func TestEditableProjectsPromptListsEachProjectWithItsPathBranchAndBase(t *testing.T) {
	t.Parallel()
	section := models.EditableProjectsPrompt([]models.EditableProject{
		{Label: "demo-1a2b3c4d", Path: "/wt/task/demo-1a2b3c4d", Branch: "iwf/fix-login-abc", BaseBranch: "main"},
		{Label: "api-9f8e7d6c", Path: "/wt/task/api-9f8e7d6c", Branch: "iwf/fix-login-abc", BaseBranch: "develop"},
	})

	assert.Contains(t, section, "## Projects")
	assert.Contains(t, section, "current directory")
	assert.Contains(t, section, "- `demo-1a2b3c4d` -> `/wt/task/demo-1a2b3c4d` (branch `iwf/fix-login-abc`, base `main`)")
	assert.Contains(t, section, "- `api-9f8e7d6c` -> `/wt/task/api-9f8e7d6c` (branch `iwf/fix-login-abc`, base `develop`)")
	assert.Less(t, strings.Index(section, "demo-1a2b3c4d"), strings.Index(section, "api-9f8e7d6c"), "the given order is kept")
}
