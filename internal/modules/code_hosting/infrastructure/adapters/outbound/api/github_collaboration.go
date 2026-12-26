//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
)

// gitHubIssueJSON is the part of a GitHub issue this module reads. Pull requests come back in the issue list too; they carry
// a pull_request key, which is how they are told apart.
type gitHubIssueJSON struct {
	Number      uint64           `json:"number"`
	Title       string           `json:"title"`
	Body        *string          `json:"body"`
	State       string           `json:"state"`
	HTMLURL     string           `json:"html_url"`
	User        *gitHubUserJSON  `json:"user"`
	PullRequest *json.RawMessage `json:"pull_request"`
}

func (j gitHubIssueJSON) toDomain() models.Issue {
	author := ""
	if j.User != nil {
		author = j.User.Login
	}
	return models.Issue{
		Number:      j.Number,
		Title:       j.Title,
		Description: stringOrEmpty(j.Body),
		State:       j.State,
		Author:      author,
		WebURL:      j.HTMLURL,
	}
}

// gitHubRepoJSON is the part of a GitHub repository this module reads.
type gitHubRepoJSON struct {
	FullName      string  `json:"full_name"`
	Description   *string `json:"description"`
	DefaultBranch string  `json:"default_branch"`
	HTMLURL       string  `json:"html_url"`
	Private       bool    `json:"private"`
}

func (j gitHubRepoJSON) toDomain() models.Repository {
	return models.Repository{
		Project:       j.FullName,
		Description:   stringOrEmpty(j.Description),
		DefaultBranch: j.DefaultBranch,
		WebURL:        j.HTMLURL,
		Private:       j.Private,
	}
}

// pageQuery is the paging every list sends: the size first, then the page, so the requests look the same across calls.
func pageQuery(page models.Page) [][2]string {
	return [][2]string{
		{"per_page", strconv.Itoa(page.Size())},
		{"page", strconv.Itoa(page.Number())},
	}
}

// ListRepositories returns one page of the repositories the token can read.
func (c *GitHubClient) ListRepositories(ctx context.Context, settings models.CodeHostSettings, page models.Page) ([]models.Repository, error) {
	path := withQuery("/user/repos", pageQuery(page)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []gitHubRepoJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	repos := make([]models.Repository, 0, len(list))
	for _, item := range list {
		repos = append(repos, item.toDomain())
	}
	return repos, nil
}

// GetRepository reads one repository.
func (c *GitHubClient) GetRepository(ctx context.Context, settings models.CodeHostSettings, project string) (models.Repository, error) {
	body, err := c.do(ctx, settings, http.MethodGet, repoPath(project), nil)
	if err != nil {
		return models.Repository{}, err
	}
	var repo gitHubRepoJSON
	if err := decodeJSON(body, &repo); err != nil {
		return models.Repository{}, err
	}
	return repo.toDomain(), nil
}

// ListIssues returns one page of the issues. The list also holds pull requests, which are left out, so a page may hold fewer
// entries than asked for.
func (c *GitHubClient) ListIssues(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.Issue, error) {
	path := withQuery(repoPath(project)+"/issues", append([][2]string{{"state", string(state)}}, pageQuery(page)...)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []gitHubIssueJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	issues := make([]models.Issue, 0, len(list))
	for _, item := range list {
		if item.PullRequest != nil {
			continue
		}
		issues = append(issues, item.toDomain())
	}
	return issues, nil
}

// GetIssue reads one issue by its number.
func (c *GitHubClient) GetIssue(ctx context.Context, settings models.CodeHostSettings, project string, number uint64) (models.Issue, error) {
	body, err := c.do(ctx, settings, http.MethodGet, fmt.Sprintf("%s/issues/%d", repoPath(project), number), nil)
	if err != nil {
		return models.Issue{}, err
	}
	var issue gitHubIssueJSON
	if err := decodeJSON(body, &issue); err != nil {
		return models.Issue{}, err
	}
	if issue.PullRequest != nil {
		return models.Issue{}, codeerrors.InvalidInput(fmt.Sprintf("#%d is a pull request; read it with get_pull_request", number))
	}
	return issue.toDomain(), nil
}

// CreateIssue opens an issue with the title and the description.
func (c *GitHubClient) CreateIssue(ctx context.Context, settings models.CodeHostSettings, project string, issue models.NewIssue) (models.Issue, error) {
	payload, err := json.Marshal(map[string]string{"title": issue.Title, "body": issue.Description})
	if err != nil {
		return models.Issue{}, codeerrors.Repository(err.Error())
	}
	body, err := c.do(ctx, settings, http.MethodPost, repoPath(project)+"/issues", payload)
	if err != nil {
		return models.Issue{}, err
	}
	var created gitHubIssueJSON
	if err := decodeJSON(body, &created); err != nil {
		return models.Issue{}, err
	}
	return created.toDomain(), nil
}

// ListMergeRequests returns one page of the pull requests. The list does not carry the mergeability, so MergeStatus is not
// meaningful on these entries.
func (c *GitHubClient) ListMergeRequests(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.MergeRequest, error) {
	path := withQuery(repoPath(project)+"/pulls", append([][2]string{{"state", string(state)}}, pageQuery(page)...)...)
	body, err := c.do(ctx, settings, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var list []pullJSON
	if err := decodeJSON(body, &list); err != nil {
		return nil, err
	}
	changes := make([]models.MergeRequest, 0, len(list))
	for _, item := range list {
		changes = append(changes, item.toDomain())
	}
	return changes, nil
}

// CreateComment comments on an issue or on a pull request. GitHub keeps the comments of a pull request in its issue thread, so
// the number is checked against the requested kind before anything is posted.
func (c *GitHubClient) CreateComment(ctx context.Context, settings models.CodeHostSettings, project string, kind models.ThreadKind, number uint64, body string) (models.Comment, error) {
	if err := c.checkThread(ctx, settings, project, kind, number); err != nil {
		return models.Comment{}, err
	}
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return models.Comment{}, codeerrors.Repository(err.Error())
	}
	answer, err := c.do(ctx, settings, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repoPath(project), number), payload)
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

// checkThread reads the number as an issue: the issue endpoint answers for pull requests too, and a pull request carries a
// pull_request key. A mismatch with the requested kind is refused.
func (c *GitHubClient) checkThread(ctx context.Context, settings models.CodeHostSettings, project string, kind models.ThreadKind, number uint64) error {
	body, err := c.do(ctx, settings, http.MethodGet, fmt.Sprintf("%s/issues/%d", repoPath(project), number), nil)
	if err != nil {
		return err
	}
	var issue gitHubIssueJSON
	if err := decodeJSON(body, &issue); err != nil {
		return err
	}
	isChange := issue.PullRequest != nil
	switch {
	case isChange && kind == models.ThreadIssue:
		return codeerrors.InvalidInput(fmt.Sprintf("#%d is a pull request, not an issue: comment on it as a pull request", number))
	case !isChange && kind == models.ThreadChange:
		return codeerrors.InvalidInput(fmt.Sprintf("#%d is an issue, not a pull request", number))
	}
	return nil
}
