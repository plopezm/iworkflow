package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/infrastructure/adapters/outbound/api"
)

// An issue creation whose answer has no key may have created the issue: the error says so, so the user checks Jira before a retry.
func TestCreateIssueWithoutAKeySaysTheIssueMayExist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	connection, err := models.NewConnection(server.URL, "secret", false)
	require.NoError(t, err)
	draft, err := models.NewIssueDraft("ABC", "Task", "Summary", "")
	require.NoError(t, err)

	_, err = api.NewJiraClient(time.Now).CreateIssue(context.Background(), connection, draft)

	require.Error(t, err)
	assert.ErrorContains(t, err, "may exist")
}

// A definite rejection (a 4xx answer) means Jira did not create the issue, so the error does not tell the user to check Jira.
func TestCreateIssueRejectedWith4xxDoesNotSayTheIssueMayExist(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"errorMessages":["rejected"]}`))
		}))
		connection, err := models.NewConnection(server.URL, "secret", false)
		require.NoError(t, err)
		draft, err := models.NewIssueDraft("ABC", "Task", "Summary", "")
		require.NoError(t, err)

		_, err = api.NewJiraClient(time.Now).CreateIssue(context.Background(), connection, draft)
		server.Close()

		require.Error(t, err, "status %d", status)
		assert.NotContains(t, err.Error(), "may exist", "status %d", status)
	}
}

// A creation that fails on the server after it was sent says the issue may exist too.
func TestCreateIssueFailingAfterItWasSentSaysTheIssueMayExist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	connection, err := models.NewConnection(server.URL, "secret", false)
	require.NoError(t, err)
	draft, err := models.NewIssueDraft("ABC", "Task", "Summary", "")
	require.NoError(t, err)

	_, err = api.NewJiraClient(time.Now).CreateIssue(context.Background(), connection, draft)

	require.Error(t, err)
	assert.ErrorContains(t, err, "may exist")
}
