package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/infrastructure/adapters/outbound/api"
)

func TestAddRemoteLinkPostsTheUrlAsGlobalIdAndObject(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":10000}`))
	}))
	defer server.Close()
	connection, err := models.NewConnection(server.URL, "secret", false)
	require.NoError(t, err)

	err = api.NewJiraClient(time.Now).AddRemoteLink(context.Background(), connection, "ABC-1", "https://git/mr/7", "MR !7: Fix")

	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "/rest/api/2/issue/ABC-1/remotelink", gotPath)
	assert.Equal(t, "https://git/mr/7", gotBody["globalId"])
	assert.Equal(t, map[string]any{"url": "https://git/mr/7", "title": "MR !7: Fix"}, gotBody["object"])
}

func TestRemoteLinksReadsUrlAndTitleAndSkipsEntriesWithoutUrl(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/rest/api/2/issue/ABC-1/remotelink", r.URL.Path)
		_, _ = w.Write([]byte(`[{"id":1,"object":{"url":"https://git/mr/7","title":"MR !7"}},{"id":2,"object":{"url":"https://x/y"}},{"id":3,"object":{"title":"no url"}}]`))
	}))
	defer server.Close()
	connection, err := models.NewConnection(server.URL, "secret", false)
	require.NoError(t, err)

	links, err := api.NewJiraClient(time.Now).RemoteLinks(context.Background(), connection, "ABC-1")

	require.NoError(t, err)
	assert.Equal(t, []models.RemoteLink{{URL: "https://git/mr/7", Title: "MR !7"}, {URL: "https://x/y", Title: "https://x/y"}}, links)
}
