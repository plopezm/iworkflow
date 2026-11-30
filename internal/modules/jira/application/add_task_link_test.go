package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/application"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
)

func issuesLinkedTo(taskID string) *fakeIssues {
	issue := issueIn("A-1", models.IssueLocalStateConverted)
	issue.TaskID = &taskID
	return &fakeIssues{issues: []models.Issue{issue}}
}

func TestAddTaskLinkAttachesTheLinkToTheIssueOfTheTask(t *testing.T) {
	client := newFakeClient()

	added, err := application.NewAddTaskLink(issuesLinkedTo("task-1"), connectedRepo(t, "https://j", "t"), client).
		Execute(context.Background(), "task-1", " https://git/mr/7 ", "MR !7")

	require.NoError(t, err)
	assert.True(t, added)
	assert.Equal(t, []string{"A-1:https://git/mr/7:MR !7"}, client.postedLinks)
}

func TestAddTaskLinkDoesNothingForATaskWithoutIssue(t *testing.T) {
	client := newFakeClient()

	added, err := application.NewAddTaskLink(&fakeIssues{}, connectedRepo(t, "https://j", "t"), client).
		Execute(context.Background(), "task-1", "https://git/mr/7", "MR !7")

	require.NoError(t, err)
	assert.False(t, added)
	assert.Empty(t, client.postedLinks)
}

func TestAddTaskLinkDoesNothingWithoutAJiraConnection(t *testing.T) {
	client := newFakeClient()

	added, err := application.NewAddTaskLink(issuesLinkedTo("task-1"), &fakeConnections{}, client).
		Execute(context.Background(), "task-1", "https://git/mr/7", "MR !7")

	require.ErrorIs(t, err, jiraerrors.NotConfigured())
	assert.False(t, added)
	assert.Empty(t, client.postedLinks)
}

func TestAddTaskLinkReportsAJiraFailure(t *testing.T) {
	client := newFakeClient()
	client.addRemoteLinkErr = assert.AnError

	added, err := application.NewAddTaskLink(issuesLinkedTo("task-1"), connectedRepo(t, "https://j", "t"), client).
		Execute(context.Background(), "task-1", "https://git/mr/7", "MR !7")

	require.ErrorIs(t, err, assert.AnError)
	assert.False(t, added)
}

func TestListIssueLinksReturnsTheLinksOfTheIssue(t *testing.T) {
	client := newFakeClient()
	client.remoteLinks = []models.RemoteLink{{URL: "https://git/mr/7", Title: "MR !7"}}

	links, err := application.NewListIssueLinks(connectedRepo(t, "https://j", "t"), client).Execute(context.Background(), "A-1")

	require.NoError(t, err)
	assert.Equal(t, client.remoteLinks, links)
}

func TestListIssueLinksNeedsAConnection(t *testing.T) {
	_, err := application.NewListIssueLinks(&fakeConnections{}, newFakeClient()).Execute(context.Background(), "A-1")

	require.ErrorIs(t, err, jiraerrors.NotConfigured())
}
