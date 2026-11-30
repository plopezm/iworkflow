package inbound

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/application"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
	"iworkflow/internal/modules/jira/presentation/state"
)

type detailConnections struct{ outbound.ConnectionRepository }

func (detailConnections) Get(context.Context) (*models.Connection, error) {
	connection, err := models.NewConnection("https://jira.example", "token", false)
	if err != nil {
		return nil, err
	}
	return &connection, nil
}

// detailClient answers the three reads of the issue detail; the rest of the client is never called.
type detailClient struct {
	outbound.JiraClient
	linksErr error
}

func (c detailClient) Comments(context.Context, models.Connection, string) ([]models.Comment, error) {
	return []models.Comment{{ID: "1", Author: "Ana", Body: "hola"}}, nil
}

func (c detailClient) RemoteLinks(context.Context, models.Connection, string) ([]models.RemoteLink, error) {
	if c.linksErr != nil {
		return nil, c.linksErr
	}
	return []models.RemoteLink{{URL: "https://git/mr/7", Title: "MR !7"}}, nil
}

func (c detailClient) Transitions(context.Context, models.Connection, string) ([]models.Transition, error) {
	return []models.Transition{{ID: "11", Name: "Hecho", ToStatus: "Done"}}, nil
}

func detailHandlers(client outbound.JiraClient) *TaskPanelHandlers {
	connections := detailConnections{}
	return NewTaskPanelHandlers(TaskPanelUseCases{
		ListComments:    application.NewListIssueComments(connections, client),
		ListLinks:       application.NewListIssueLinks(connections, client),
		ListTransitions: application.NewListIssueTransitions(connections, client),
	})
}

func TestLoadIssueDetailFillsCommentsLinksAndTransitions(t *testing.T) {
	var view state.TaskPanelView

	detailHandlers(detailClient{}).loadIssueDetail(context.Background(), "A-1", &view)

	require.Len(t, view.Comments, 1)
	require.Len(t, view.Links, 1)
	assert.Equal(t, "https://git/mr/7", view.Links[0].URL)
	require.Len(t, view.Transitions, 1)
	assert.Empty(t, view.CommentsErr+view.LinksErr+view.TransitionsErr)
}

func TestLoadIssueDetailKeepsTheOtherSectionsWhenTheLinksReadFails(t *testing.T) {
	var view state.TaskPanelView

	detailHandlers(detailClient{linksErr: errors.New("Jira no responde")}).loadIssueDetail(context.Background(), "A-1", &view)

	assert.Equal(t, "Jira no responde", view.LinksErr)
	assert.Empty(t, view.Links)
	require.Len(t, view.Comments, 1)
	require.Len(t, view.Transitions, 1)
	assert.Empty(t, view.CommentsErr+view.TransitionsErr)
}

func TestLoadIssueDetailRecoversAPanickingReadAndKeepsTheOtherSections(t *testing.T) {
	handlers := detailHandlers(detailClient{})
	handlers.uc.ListLinks = nil // dereferencing it panics inside the goroutine of the read
	var view state.TaskPanelView

	require.NotPanics(t, func() { handlers.loadIssueDetail(context.Background(), "A-1", &view) })

	assert.NotEmpty(t, view.LinksErr)
	assert.Empty(t, view.Links)
	require.Len(t, view.Comments, 1)
	require.Len(t, view.Transitions, 1)
}
