package api_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/infrastructure/adapters/outbound/api"
)

func TestGetIssueLogsAndKeepsTheSubtaskWithoutEpicWhenItsParentCannotBeRead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/field"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/issue/SUB-2"):
			_, _ = w.Write([]byte(`{"key":"SUB-2","fields":{"summary":"child","parent":{"key":"TASK-1","fields":{"issuetype":{"name":"Task"}}}}}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	connection, err := models.NewConnection(server.URL, "secret", false)
	require.NoError(t, err)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	issue, err := api.NewJiraClient(time.Now).GetIssue(context.Background(), connection, "SUB-2")

	require.NoError(t, err)
	require.NotNil(t, issue.ParentKey)
	assert.Equal(t, "TASK-1", *issue.ParentKey)
	assert.Nil(t, issue.EpicKey, "a parent that cannot be read leaves the subtask without epic")
	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "parent=TASK-1")
	assert.Contains(t, logs.String(), "subtask=SUB-2")
}
