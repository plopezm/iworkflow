package dto_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/infrastructure/adapters/inbound/dto"
)

func TestConvertDTOCarriesTheEditableProjectsInOrderWithTheirBaseBranch(t *testing.T) {
	request := dto.ConvertIssueDTO{
		Key:                 "A-1",
		ProjectIDs:          []string{"w3", "w2"},
		ProjectBaseBranches: map[string]string{"w2": "develop"},
	}.ToConversionRequest()

	assert.Equal(t, []models.ConversionProject{
		{WorkspaceID: "w3"},
		{WorkspaceID: "w2", BaseBranch: "develop"},
	}, request.Projects)
}
