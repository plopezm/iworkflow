package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/jira/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/jira/presentation/state"
)

func TestConvertIssueViewModeOfPicksEditableOverRelated(t *testing.T) {
	view := state.ConvertIssueView{Preparation: dto.ConversionPreparationDTO{
		RelatedProjectIDs: []string{"read", "both"},
		ProjectIDs:        []string{"edit", "both"},
	}}
	tests := map[string]string{
		"read":  state.ProjectModeRead,
		"edit":  state.ProjectModeEdit,
		"both":  state.ProjectModeEdit,
		"other": state.ProjectModeNone,
	}
	for id, want := range tests {
		assert.Equal(t, want, view.ModeOf(id), id)
	}
}
