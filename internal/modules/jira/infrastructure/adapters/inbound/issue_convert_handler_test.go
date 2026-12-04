package inbound

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/application"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// convertIssues serves one imported issue; the other repository calls are never reached by the conversion form.
type convertIssues struct {
	outbound.IssueRepository
	issue models.Issue
}

func (c convertIssues) Find(context.Context, string) (*models.Issue, error) {
	issue := c.issue
	return &issue, nil
}

// convertCatalog serves the workspaces of the conversion form.
type convertCatalog struct {
	outbound.WorkspaceCatalog
	workspaces []models.WorkspaceOption
}

func (c convertCatalog) Workspaces(context.Context) ([]models.WorkspaceOption, error) {
	return c.workspaces, nil
}

// TestConvertHandlerShowsTheFormAgainWithTheSamePicks posts a conversion that fails validation (no title) and checks
// the form comes back with the workspaces, modes and base branches the user chose.
func TestConvertHandlerShowsTheFormAgainWithTheSamePicks(t *testing.T) {
	issues := convertIssues{issue: models.Issue{Remote: models.RemoteIssue{Key: "A-1", Summary: "s"}}}
	catalog := convertCatalog{workspaces: []models.WorkspaceOption{
		{ID: "w1", Name: "one", Path: "/a"},
		{ID: "w2", Name: "two", Path: "/b"},
		{ID: "w3", Name: "three", Path: "/c"},
		{ID: "w4", Name: "four", Path: "/d"},
	}}
	handlers := &IssueHandlers{
		PrepareConversion: application.NewPrepareConversion(issues, catalog),
		ConvertIssue:      application.NewConvertIssue(issues, nil), // fails at validation, before any task is created
	}
	form := url.Values{
		"workspace_id":                {"w1"},
		"title":                       {""},
		"prompt":                      {"p"},
		"priority":                    {"normal"},
		"project_id":                  {"w3"},
		"project_base_branch_w3":      {"develop"},
		"related_project_id":          {"w4"},
		"project_base_branch_unknown": {"ignored"},
	}
	req := httptest.NewRequest(http.MethodPost, "/jira/A-1/convert", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("key", "A-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))
	rec := httptest.NewRecorder()

	handlers.ConvertHandler(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, html.EscapeString(jiraerrors.EmptyTitle().Error()), "the validation error is shown")
	assert.Regexp(t, `<input[^>]*value="w3"[^>]*data-project-mode="edit"[^>]*checked`, body, "the editable pick is kept")
	assert.Regexp(t, `<input[^>]*value="w4"[^>]*data-project-mode="read"[^>]*checked`, body, "the related pick is kept")
	assert.Contains(t, body, "base_branch=develop", "the base branch of the editable pick is kept")
	assert.Regexp(t, `<option[^>]*value="w1"[^>]*selected`, body, "the workspace of the task stays selected")
}
