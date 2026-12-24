//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

// gitLabIssueJSON is the part of a GitLab issue this module reads.
type gitLabIssueJSON struct {
	IID         uint64          `json:"iid"`
	Title       string          `json:"title"`
	Description *string         `json:"description"`
	State       string          `json:"state"`
	WebURL      string          `json:"web_url"`
	Author      *gitLabUserJSON `json:"author"`
}

func (j gitLabIssueJSON) toDomain() models.Issue {
	author := ""
	if j.Author != nil {
		author = j.Author.Username
	}
	state := j.State
	if state == "opened" {
		state = "open"
	}
	return models.Issue{
		Number:      j.IID,
		Title:       j.Title,
		Description: stringOrEmpty(j.Description),
		State:       state,
		Author:      author,
		WebURL:      j.WebURL,
	}
}

// gitLabRepoJSON is the part of a GitLab project this module reads.
type gitLabRepoJSON struct {
	PathWithNamespace string  `json:"path_with_namespace"`
	Description       *string `json:"description"`
	DefaultBranch     string  `json:"default_branch"`
	WebURL            string  `json:"web_url"`
	Visibility        string  `json:"visibility"`
}

func (j gitLabRepoJSON) toDomain() models.Repository {
	return models.Repository{
		Project:       j.PathWithNamespace,
		Description:   stringOrEmpty(j.Description),
		DefaultBranch: j.DefaultBranch,
		WebURL:        j.WebURL,
		// Anything that is not public is shown as private: a bot must not treat an internal project as public.
		Private: j.Visibility != "public",
	}
}

// gitLabListState maps the neutral state to GitLab's: `open` is `opened`; closed and all are the same words.
func gitLabListState(state models.ListState) string {
	if state == models.StateOpen {
		return "opened"
	}
	return string(state)
}

// ListRepositories returns one page of the projects the token is a member of.
func (c *GitLabClient) ListRepositories(ctx context.Context, settings models.CodeHostSettings, page models.Page) ([]models.Repository, error) {
	path := withQuery("/projects", append([][2]string{{"membership", "true"}, {"simple", "true"}}, pageQuery(page)...)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []gitLabRepoJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	repos := make([]models.Repository, 0, len(list))
	for _, item := range list {
		repos = append(repos, item.toDomain())
	}
	return repos, nil
}

// GetRepository reads one project.
func (c *GitLabClient) GetRepository(ctx context.Context, settings models.CodeHostSettings, project string) (models.Repository, error) {
	body, err := c.do(ctx, settings, http.MethodGet, fmt.Sprintf("/projects/%s", encodeComponent(project)), nil)
	if err != nil {
		return models.Repository{}, err
	}
	var repo gitLabRepoJSON
	if err := decodeJSON(body, &repo); err != nil {
		return models.Repository{}, err
	}
	return repo.toDomain(), nil
}

// ListIssues returns one page of the issues of the project.
func (c *GitLabClient) ListIssues(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.Issue, error) {
	path := withQuery(fmt.Sprintf("/projects/%s/issues", encodeComponent(project)), append([][2]string{{"state", gitLabListState(state)}}, pageQuery(page)...)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []gitLabIssueJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	issues := make([]models.Issue, 0, len(list))
	for _, item := range list {
		issues = append(issues, item.toDomain())
	}
	return issues, nil
}

// GetIssue reads one issue by its iid.
func (c *GitLabClient) GetIssue(ctx context.Context, settings models.CodeHostSettings, project string, number uint64) (models.Issue, error) {
	body, err := c.do(ctx, settings, http.MethodGet, fmt.Sprintf("/projects/%s/issues/%d", encodeComponent(project), number), nil)
	if err != nil {
		return models.Issue{}, err
	}
	var issue gitLabIssueJSON
	if err := decodeJSON(body, &issue); err != nil {
		return models.Issue{}, err
	}
	return issue.toDomain(), nil
}

// CreateIssue opens an issue with the title and the description.
func (c *GitLabClient) CreateIssue(ctx context.Context, settings models.CodeHostSettings, project string, issue models.NewIssue) (models.Issue, error) {
	payload, err := json.Marshal(map[string]string{"title": issue.Title, "description": issue.Description})
	if err != nil {
		return models.Issue{}, codeerrors.Repository(err.Error())
	}
	body, err := c.do(ctx, settings, http.MethodPost, fmt.Sprintf("/projects/%s/issues", encodeComponent(project)), payload)
	if err != nil {
		return models.Issue{}, err
	}
	var created gitLabIssueJSON
	if err := decodeJSON(body, &created); err != nil {
		return models.Issue{}, err
	}
	return created.toDomain(), nil
}

// ListMergeRequests returns one page of the merge requests of the project.
func (c *GitLabClient) ListMergeRequests(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.MergeRequest, error) {
	path := withQuery(fmt.Sprintf("/projects/%s/merge_requests", encodeComponent(project)), append([][2]string{{"state", gitLabListState(state)}}, pageQuery(page)...)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []gitLabMergeRequestJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	changes := make([]models.MergeRequest, 0, len(list))
	for _, item := range list {
		changes = append(changes, item.toDomain())
	}
	return changes, nil
}

// CreateComment adds a note to an issue or to a merge request. Notes are never edited or deleted here.
func (c *GitLabClient) CreateComment(ctx context.Context, settings models.CodeHostSettings, project string, kind models.ThreadKind, number uint64, body string) (models.Comment, error) {
	thread := "issues"
	if kind == models.ThreadChange {
		thread = "merge_requests"
	}
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return models.Comment{}, codeerrors.Repository(err.Error())
	}
	answer, err := c.do(ctx, settings, http.MethodPost, fmt.Sprintf("/projects/%s/%s/%d/notes", encodeComponent(project), thread, number), payload)
	if err != nil {
		return models.Comment{}, err
	}
	var created struct {
		ID uint64 `json:"id"`
	}
	if err := decodeJSON(answer, &created); err != nil {
		return models.Comment{}, err
	}
	return models.Comment{ID: created.ID}, nil
}
