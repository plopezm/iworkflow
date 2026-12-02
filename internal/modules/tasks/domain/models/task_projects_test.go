package models_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

func newTaskForProjects(own string, projects []models.TaskProject, related []string) models.NewTask {
	return models.NewTask{WorkspaceID: own, Prompt: "p", Projects: projects, RelatedProjectIDs: related}
}

// Validated trims ids and base branches, drops blanks, the own workspace and duplicates, and keeps the order.
func TestNewTaskValidatedNormalizesProjects(t *testing.T) {
	t.Parallel()
	own, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString()
	input := newTaskForProjects(own, []models.TaskProject{
		{WorkspaceID: " " + b + " ", BaseBranch: " develop "},
		{WorkspaceID: ""},
		{WorkspaceID: own},
		{WorkspaceID: a},
		{WorkspaceID: b, BaseBranch: "other"},
	}, nil)

	validated, err := input.Validated()

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: b, BaseBranch: "develop"}, {WorkspaceID: a}}, validated.Projects)
}

// A project that is not a UUID rejects the input.
func TestNewTaskValidatedRejectsInvalidProject(t *testing.T) {
	t.Parallel()
	input := newTaskForProjects(uuid.NewString(), []models.TaskProject{{WorkspaceID: "no-es-uuid"}}, nil)

	_, err := input.Validated()

	require.ErrorIs(t, err, werrors.InvalidTaskProject("no-es-uuid"))
}

// An editable project is not also read-only: it leaves the related list.
func TestNewTaskValidatedEditableProjectLeavesRelatedList(t *testing.T) {
	t.Parallel()
	own, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString()
	input := newTaskForProjects(own, []models.TaskProject{{WorkspaceID: a}}, []string{a, b})

	validated, err := input.Validated()

	require.NoError(t, err)
	assert.Equal(t, []string{b}, validated.RelatedProjectIDs)
}
