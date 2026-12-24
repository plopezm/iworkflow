package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/application"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
)

// botFixture is a configured Jira connection and a client that answers without a network.
func botFixture(t *testing.T) (*fakeConnections, *fakeClient) {
	t.Helper()
	connection, err := models.NewConnection("https://jira.example.test", "tok-1", false)
	require.NoError(t, err)
	return &fakeConnections{stored: &connection}, newFakeClient()
}

// The bot's search is one window: the page size is kept between 1 and 50 (20 when unset) and the start is never negative.
func TestSearchIssuesBoundsTheWindow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		startAt    int
		maxResults int
		wantStart  int
		wantMax    int
	}{
		{name: "unset size uses the default", startAt: 0, maxResults: 0, wantStart: 0, wantMax: 20},
		{name: "size above the cap is capped", startAt: 0, maxResults: 500, wantStart: 0, wantMax: 50},
		{name: "size inside the limits is kept", startAt: 4, maxResults: 7, wantStart: 4, wantMax: 7},
		{name: "negative start becomes zero", startAt: -3, maxResults: 5, wantStart: 0, wantMax: 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			connections, client := botFixture(t)
			use := application.NewSearchIssues(connections, client)

			_, err := use.Execute(context.Background(), "project = PROJ", tc.startAt, tc.maxResults)

			require.NoError(t, err)
			require.Len(t, client.pageRequests, 1)
			assert.Equal(t, fakePageRequest{jql: "project = PROJ", startAt: tc.wantStart, maxResults: tc.wantMax}, client.pageRequests[0])
		})
	}
}

func TestSearchIssuesRefusesABlankJQLBeforeCallingJira(t *testing.T) {
	t.Parallel()
	connections, client := botFixture(t)

	_, err := application.NewSearchIssues(connections, client).Execute(context.Background(), "   ", 0, 10)

	require.Error(t, err)
	assert.True(t, errors.Is(err, jiraerrors.InvalidInput("")))
	assert.Zero(t, client.calls["search_page"])
}

func TestSearchIssuesWithoutConnectionIsNotConfigured(t *testing.T) {
	t.Parallel()
	_, client := botFixture(t)
	connections := &fakeConnections{}

	_, err := application.NewSearchIssues(connections, client).Execute(context.Background(), "project = PROJ", 0, 10)

	assert.True(t, errors.Is(err, jiraerrors.NotConfigured()))
	assert.Zero(t, client.calls["search_page"])
}

// A read goes to Jira live: the issue does not have to be imported in iworkflow first.
func TestGetRemoteIssueRefusesAnInvalidKeyAndReadsLive(t *testing.T) {
	t.Parallel()
	connections, client := botFixture(t)
	client.getIssueFn = func(key string) (models.RemoteIssue, error) {
		return models.RemoteIssue{Key: key, Summary: "resumen"}, nil
	}
	use := application.NewGetRemoteIssue(connections, client)

	_, err := use.Execute(context.Background(), "not a key")
	require.Error(t, err)
	assert.True(t, errors.Is(err, jiraerrors.InvalidIssueKey("")))
	assert.Zero(t, client.calls["get_issue"])

	issue, err := use.Execute(context.Background(), "PROJ-8")
	require.NoError(t, err)
	assert.Equal(t, "PROJ-8", issue.Key)
	assert.Equal(t, "resumen", issue.Summary)
	assert.Equal(t, 1, client.calls["get_issue"])
}

func TestCreateIssueSendsTheDraftAndReturnsTheKey(t *testing.T) {
	t.Parallel()
	connections, client := botFixture(t)
	client.createIssueFn = func(models.IssueDraft) (string, error) { return "PROJ-9", nil }
	draft, err := models.NewIssueDraft("proj", "Task", "Revisar", "")
	require.NoError(t, err)

	key, err := application.NewCreateIssue(connections, client).Execute(context.Background(), draft)

	require.NoError(t, err)
	assert.Equal(t, "PROJ-9", key)
	require.Len(t, client.createdDrafts, 1)
	assert.Equal(t, "PROJ", client.createdDrafts[0].ProjectKey())
	assert.Equal(t, "Revisar", client.createdDrafts[0].Summary())
}

func TestTransitionRemoteIssueRefusesABadTransitionID(t *testing.T) {
	t.Parallel()
	for _, transitionID := range []string{"", "  ", "abc", "31; DROP"} {
		connections, client := botFixture(t)

		err := application.NewTransitionRemoteIssue(connections, client).Execute(context.Background(), "PROJ-1", transitionID)

		require.Error(t, err, transitionID)
		assert.True(t, errors.Is(err, jiraerrors.InvalidInput("")), transitionID)
		assert.Zero(t, client.calls["transition"], transitionID)
	}
}

// The issue does not have to be imported: the transition goes to Jira directly.
func TestTransitionRemoteIssueTransitionsWithoutALocalCopy(t *testing.T) {
	t.Parallel()
	connections, client := botFixture(t)
	var gotKey, gotID string
	client.transitionFn = func(key string, transitionID string) error {
		gotKey, gotID = key, transitionID
		return nil
	}

	err := application.NewTransitionRemoteIssue(connections, client).Execute(context.Background(), "PROJ-1", " 31 ")

	require.NoError(t, err)
	assert.Equal(t, "PROJ-1", gotKey)
	assert.Equal(t, "31", gotID)
	assert.Equal(t, 1, client.calls["transition"])
}
