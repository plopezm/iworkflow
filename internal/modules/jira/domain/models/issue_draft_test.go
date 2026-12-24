package models_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
)

func TestNewIssueDraftNormalisesAndKeepsTheFields(t *testing.T) {
	t.Parallel()
	draft, err := models.NewIssueDraft(" proj_1 ", " Task ", " Resumen ", "Descripción")
	require.NoError(t, err)
	assert.Equal(t, "PROJ_1", draft.ProjectKey())
	assert.Equal(t, "Task", draft.IssueType())
	assert.Equal(t, "Resumen", draft.Summary())
	assert.Equal(t, "Descripción", draft.Description())
}

func TestNewIssueDraftRefusesInvalidFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		project     string
		issueType   string
		summary     string
		description string
	}{
		{name: "empty project", project: "", issueType: "Task", summary: "x"},
		{name: "project starts with a digit", project: "1PROJ", issueType: "Task", summary: "x"},
		{name: "project with a dash", project: "PR-OJ", issueType: "Task", summary: "x"},
		{name: "empty issue type", project: "PROJ", issueType: "  ", summary: "x"},
		{name: "blank summary", project: "PROJ", issueType: "Task", summary: "   "},
		{name: "summary too long", project: "PROJ", issueType: "Task", summary: strings.Repeat("a", 256)},
		{name: "description too long", project: "PROJ", issueType: "Task", summary: "x", description: strings.Repeat("a", 20001)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := models.NewIssueDraft(tc.project, tc.issueType, tc.summary, tc.description)
			require.Error(t, err)
			assert.True(t, errors.Is(err, jiraerrors.InvalidInput("")))
		})
	}
}

func TestNewIssueDraftAcceptsTheLimits(t *testing.T) {
	t.Parallel()
	_, err := models.NewIssueDraft("PROJ", "Task", strings.Repeat("a", 255), strings.Repeat("a", 20000))
	require.NoError(t, err)
}
