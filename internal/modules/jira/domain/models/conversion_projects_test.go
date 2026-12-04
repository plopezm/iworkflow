package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/domain/models"
)

func TestValidatedCleansTheEditableProjects(t *testing.T) {
	tests := map[string]struct {
		projects []models.ConversionProject
		want     []models.ConversionProject
	}{
		"trims, drops blanks and keeps the order": {
			projects: []models.ConversionProject{{WorkspaceID: " a ", BaseBranch: " develop "}, {WorkspaceID: " "}, {WorkspaceID: "b"}},
			want:     []models.ConversionProject{{WorkspaceID: "a", BaseBranch: "develop"}, {WorkspaceID: "b"}},
		},
		"drops the primary workspace and repeated ids, the first pick wins": {
			projects: []models.ConversionProject{{WorkspaceID: "ws"}, {WorkspaceID: "a", BaseBranch: "dev"}, {WorkspaceID: " a ", BaseBranch: "other"}},
			want:     []models.ConversionProject{{WorkspaceID: "a", BaseBranch: "dev"}},
		},
		"no projects stays empty": {
			projects: nil,
			want:     nil,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			input := request()
			input.Projects = tc.projects

			valid, err := input.Validated()

			require.NoError(t, err)
			assert.Equal(t, tc.want, valid.Projects)
		})
	}
}

func TestValidatedRelatedProjectsDropTheEditableOnes(t *testing.T) {
	input := request()
	input.RelatedProjectIDs = []string{"a", "b", "c", "ws", "b"}
	input.Projects = []models.ConversionProject{{WorkspaceID: "b", BaseBranch: "main"}}

	valid, err := input.Validated()

	require.NoError(t, err)
	assert.Equal(t, []string{"a", "c"}, valid.RelatedProjectIDs, "an id chosen as editable is never also related")
	assert.Equal(t, []models.ConversionProject{{WorkspaceID: "b", BaseBranch: "main"}}, valid.Projects)
}
