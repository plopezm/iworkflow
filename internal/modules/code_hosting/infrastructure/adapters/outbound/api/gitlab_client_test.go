package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

const testGitLabToken = "glpat-test"

// gitLabRecorder is a fake GitLab instance that records what the client sends. The handler runs on the
// server goroutine, so the records are guarded and read back through a snapshot.
type gitLabRecorder struct {
	mu       sync.Mutex
	requests []*http.Request
	tokens   [][]string
}

func (rec *gitLabRecorder) record(r *http.Request) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.requests = append(rec.requests, r)
	rec.tokens = append(rec.tokens, r.Header.Values(gitLabTokenHeader))
}

// snapshot returns the requests and their PRIVATE-TOKEN values, in the order the client sent them.
func (rec *gitLabRecorder) snapshot() ([]*http.Request, [][]string) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]*http.Request(nil), rec.requests...), append([][]string(nil), rec.tokens...)
}

// paths returns the request paths the client hit, in order.
func (rec *gitLabRecorder) paths() []string {
	requests, _ := rec.snapshot()
	paths := make([]string, 0, len(requests))
	for _, r := range requests {
		paths = append(paths, r.URL.Path)
	}
	return paths
}

// writeJSON answers with the value. It runs on the server goroutine, so it reports with t.Errorf, never
// with require.
func writeJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("encode fake GitLab answer: %v", err)
	}
}

func newGitLabSettings(t *testing.T, server *httptest.Server) models.CodeHostSettings {
	t.Helper()
	settings, err := models.NewCodeHostSettings(models.GitLab, server.URL, testGitLabToken, true)
	require.NoError(t, err)
	return settings
}

// newFakeGitLab serves the routes and records every request. The instance uses a self-signed
// certificate, so the settings accept untrusted TLS.
func newFakeGitLab(t *testing.T, routes http.HandlerFunc) (*httptest.Server, *gitLabRecorder) {
	t.Helper()
	rec := &gitLabRecorder{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		routes(w, r)
	}))
	t.Cleanup(server.Close)
	return server, rec
}

func TestGetMergeRequestAsksGitLabToRecheckTheMergeStatus(t *testing.T) {
	server, rec := newFakeGitLab(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"iid": 7, "state": "opened", "merge_status": "mergeable"})
	})
	client := NewGitLabClient(NewClientManager())

	mr, err := client.GetMergeRequest(context.Background(), newGitLabSettings(t, server), "42", 7)

	require.NoError(t, err)
	require.Equal(t, uint64(7), mr.IID)
	requests, tokens := rec.snapshot()
	require.Len(t, requests, 1)
	require.Equal(t, "/api/v4/projects/42/merge_requests/7", requests[0].URL.Path)
	require.Equal(t, "true", requests[0].URL.Query().Get("with_merge_status_recheck"))
	require.Equal(t, [][]string{{testGitLabToken}}, tokens)
}

func TestFindLatestMergeRequestReReadsAnOpenRequestToGetItsFreshStatus(t *testing.T) {
	server, rec := newFakeGitLab(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/42/merge_requests":
			writeJSON(t, w, http.StatusOK, []map[string]any{
				{"iid": 7, "title": "listed", "state": "opened", "merge_status": "unchecked", "has_conflicts": false},
			})
		case "/api/v4/projects/42/merge_requests/7":
			writeJSON(t, w, http.StatusOK, map[string]any{
				"iid": 7, "title": "listed", "state": "opened", "merge_status": "cannot_be_merged", "has_conflicts": true,
			})
		default:
			http.NotFound(w, r)
		}
	})
	client := NewGitLabClient(NewClientManager())

	found, err := client.FindLatestMergeRequest(context.Background(), newGitLabSettings(t, server), "42", "feature")

	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, "cannot_be_merged", found.MergeStatus)
	require.True(t, found.HasConflicts)
	requests, tokens := rec.snapshot()
	require.Equal(t, []string{"/api/v4/projects/42/merge_requests", "/api/v4/projects/42/merge_requests/7"}, rec.paths())
	require.Equal(t, "true", requests[1].URL.Query().Get("with_merge_status_recheck"))
	require.Equal(t, [][]string{{testGitLabToken}, {testGitLabToken}}, tokens, "the token is sent once per request")
}

func TestFindLatestMergeRequestDoesNotReReadAClosedOrMergedRequest(t *testing.T) {
	server, rec := newFakeGitLab(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, []map[string]any{
			{"iid": 5, "title": "old", "state": "merged", "merge_status": "can_be_merged", "has_conflicts": false},
		})
	})
	client := NewGitLabClient(NewClientManager())

	found, err := client.FindLatestMergeRequest(context.Background(), newGitLabSettings(t, server), "42", "feature")

	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, "merged", found.State)
	require.Equal(t, "can_be_merged", found.MergeStatus)
	require.Equal(t, []string{"/api/v4/projects/42/merge_requests"}, rec.paths(), "only the list is read")
}

func TestFindLatestMergeRequestKeepsTheListedStatusWhenTheRecheckFails(t *testing.T) {
	server, rec := newFakeGitLab(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v4/projects/42/merge_requests" {
			writeJSON(t, w, http.StatusOK, []map[string]any{
				{"iid": 7, "title": "listed", "state": "opened", "merge_status": "unchecked", "has_conflicts": false},
			})
			return
		}
		writeJSON(t, w, http.StatusInternalServerError, map[string]string{"message": "boom"})
	})
	client := NewGitLabClient(NewClientManager())

	found, err := client.FindLatestMergeRequest(context.Background(), newGitLabSettings(t, server), "42", "feature")

	require.NoError(t, err, "a failed recheck is not an error of the lookup")
	require.NotNil(t, found)
	require.Equal(t, "unchecked", found.MergeStatus)
	require.False(t, found.HasConflicts)
	require.Equal(t, []string{"/api/v4/projects/42/merge_requests", "/api/v4/projects/42/merge_requests/7"}, rec.paths())
}
