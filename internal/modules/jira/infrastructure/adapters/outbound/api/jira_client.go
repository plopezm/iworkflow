// Package api implements the Jira client port over the REST API v2 of a Jira Server/Data Center.
//
//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package api

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

const (
	requestTimeout = 30 * time.Second
	connectTimeout = 10 * time.Second
	// maxRedirects is the redirect budget of net/http's default policy, which the Rust client used too.
	maxRedirects = 10
	// maxResponseBytes bounds what is read from one answer; a broad JQL or a hostile server cannot exhaust memory.
	maxResponseBytes = 8 << 20
	pageSize         = 100
	maxComments      = 200
)

// MaxImportedIssues bounds the issues imported per sync, so a broad JQL cannot flood the local database.
const MaxImportedIssues = 500

// JiraClient talks to Jira over HTTP(S) with a Bearer personal access token.
//
// Credentials stay out of URLs and errors: the token travels only in the Authorization header, and
// an error carries the text of the server, never the request.
type JiraClient struct {
	strict  *http.Client
	lenient *http.Client
	now     func() time.Time
	// mu guards epicFields, the Epic Link field id found for each server.
	mu         sync.Mutex
	epicFields map[string]string
}

var _ outbound.JiraClient = (*JiraClient)(nil)

// NewJiraClient builds the client. Two HTTP clients are kept: one verifies certificates strictly and
// one accepts untrusted certificates, because that is a property of the server the user configured.
func NewJiraClient(now func() time.Time) *JiraClient {
	return &JiraClient{strict: newHTTPClient(false), lenient: newHTTPClient(true), now: now, epicFields: map[string]string{}}
}

// Verify checks URL and token and returns the display name of the authenticated user.
func (c *JiraClient) Verify(ctx context.Context, connection models.Connection) (string, error) {
	body, err := c.send(ctx, connection, http.MethodGet, "myself", nil, nil, "")
	if err != nil {
		return "", err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return "", err
	}
	if name := textAt(doc, "/displayName"); name != nil {
		return *name, nil
	}
	if name := textAt(doc, "/name"); name != nil {
		return *name, nil
	}
	return "", nil
}

// Search returns the issues of one JQL query, following the pages up to MaxImportedIssues.
func (c *JiraClient) Search(ctx context.Context, connection models.Connection, jql string) (models.SearchResult, error) {
	epicField := c.epicField(ctx, connection)
	var all []models.RemoteIssue
	startAt := 0
	more := false
	for {
		query := url.Values{}
		query.Set("jql", jql)
		query.Set("fields", fieldList(epicField))
		query.Set("startAt", strconv.Itoa(startAt))
		query.Set("maxResults", strconv.Itoa(pageSize))
		body, err := c.send(ctx, connection, http.MethodGet, "search", query, nil, "")
		if err != nil {
			return models.SearchResult{}, err
		}
		doc, err := decodeDocument(body)
		if err != nil {
			return models.SearchResult{}, err
		}
		page, next, total, err := searchPageFromJSON(connection, c.now, epicField, doc)
		if err != nil {
			return models.SearchResult{}, err
		}
		all = append(all, page...)
		more = len(page) > 0 && next < total
		if !more || len(all) >= MaxImportedIssues {
			break
		}
		startAt = next
	}
	truncated := more
	if len(all) > MaxImportedIssues {
		all = all[:MaxImportedIssues]
		truncated = true
	}
	c.inheritParentEpics(ctx, connection, all)
	return models.SearchResult{Issues: all, Truncated: truncated}, nil
}

// SearchPage returns one window of a JQL search. The window is sent as asked, so the caller bounds what Jira returns.
func (c *JiraClient) SearchPage(ctx context.Context, connection models.Connection, jql string, startAt int, maxResults int) (models.SearchPage, error) {
	epicField := c.epicField(ctx, connection)
	query := url.Values{}
	query.Set("jql", jql)
	query.Set("fields", fieldList(epicField))
	query.Set("startAt", strconv.Itoa(startAt))
	query.Set("maxResults", strconv.Itoa(maxResults))
	body, err := c.send(ctx, connection, http.MethodGet, "search", query, nil, "")
	if err != nil {
		return models.SearchPage{}, err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return models.SearchPage{}, err
	}
	issues, next, total, err := searchPageFromJSON(connection, c.now, epicField, doc)
	if err != nil {
		return models.SearchPage{}, err
	}
	c.inheritParentEpics(ctx, connection, issues)
	return models.SearchPage{Issues: issues, StartAt: startAt, Total: total, NextStartAt: next}, nil
}

// issueMayExist is the note an error of a creation carries once the request was sent: a failed or unreadable answer does not prove
// that the issue was not created, so the user checks Jira before a retry.
const issueMayExist = "the issue may exist: check Jira before creating it again"

// CreateIssue creates an issue in the draft's project and returns its key. An answer without a key is an error: the caller
// could not tell which issue was created.
func (c *JiraClient) CreateIssue(ctx context.Context, connection models.Connection, draft models.IssueDraft) (string, error) {
	fields := map[string]any{
		"project":   map[string]any{"key": draft.ProjectKey()},
		"issuetype": map[string]any{"name": draft.IssueType()},
		"summary":   draft.Summary(),
	}
	if draft.Description() != "" {
		fields["description"] = draft.Description()
	}
	payload, err := encodePayload(map[string]any{"fields": fields})
	if err != nil {
		return "", err
	}
	body, err := c.send(ctx, connection, http.MethodPost, "issue", nil, payload, "")
	if err != nil {
		return "", withIssueNote(err)
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return "", withIssueNote(err)
	}
	key := textAt(doc, "/key")
	if key == nil || *key == "" {
		return "", jiraerrors.Remote("la respuesta no indica la clave de la incidencia creada; " + issueMayExist)
	}
	return *key, nil
}

// refusedError marks an error answered with a 4xx status: Jira refused the request, so nothing was applied. It keeps the
// message and the kind of the error it wraps.
type refusedError struct{ err error }

func (e refusedError) Error() string { return e.err.Error() }

func (e refusedError) Unwrap() error { return e.err }

// withIssueNote adds the may-exist note unless Jira refused the request. A transport failure, a server error or an
// unreadable answer may come after Jira applied the creation, so those keep the note.
func withIssueNote(err error) error {
	var refused refusedError
	if errors.As(err, &refused) {
		return err
	}
	return fmt.Errorf("%w; %s", err, issueMayExist)
}

// inheritParentEpics gives the subtasks without an Epic the Epic of their parent task, so they show
// up inside it. The parent comes from the same result when present, else it is read from Jira; a
// failed read leaves the subtask without Epic.
func (c *JiraClient) inheritParentEpics(ctx context.Context, connection models.Connection, issues []models.RemoteIssue) {
	epics := make(map[string]*string, len(issues))
	for _, issue := range issues {
		epics[issue.Key] = issue.EpicKey
	}
	for index := range issues {
		if issues[index].ParentKey == nil || issues[index].EpicKey != nil {
			continue
		}
		parent := *issues[index].ParentKey
		epic, known := epics[parent]
		if !known {
			remote, err := c.GetIssue(ctx, connection, parent)
			if err != nil {
				slog.WarnContext(ctx, "jira: reading the parent task to inherit its epic failed", "parent", parent, "subtask", issues[index].Key, "error", err)
			} else {
				epic = remote.EpicKey
			}
			// A failed read is cached as "no epic" on purpose: the same parent is not asked for again within this
			// pass, and its subtasks stay without an inherited epic.
			epics[parent] = epic
		}
		issues[index].EpicKey = epic
	}
}

// GetIssue reads one issue. A key that is not a plain PROJ-123 key is refused before any request.
func (c *JiraClient) GetIssue(ctx context.Context, connection models.Connection, key string) (models.RemoteIssue, error) {
	path, err := issuePath(key, "")
	if err != nil {
		return models.RemoteIssue{}, err
	}
	epicField := c.epicField(ctx, connection)
	query := url.Values{"fields": {fieldList(epicField)}}
	body, err := c.send(ctx, connection, http.MethodGet, path, query, nil, key)
	if err != nil {
		return models.RemoteIssue{}, err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return models.RemoteIssue{}, err
	}
	issue, err := issueFromJSON(connection, c.now, epicField, doc)
	if err != nil {
		return models.RemoteIssue{}, err
	}
	single := []models.RemoteIssue{issue}
	c.inheritParentEpics(ctx, connection, single)
	return single[0], nil
}

// epicField returns the id of the Epic Link custom field of the instance, cached per server. A
// failed lookup is not fatal and not cached: issues are then imported without an Epic Link.
func (c *JiraClient) epicField(ctx context.Context, connection models.Connection) string {
	server := connection.APIURL("")
	c.mu.Lock()
	cached, known := c.epicFields[server]
	c.mu.Unlock()
	if known {
		return cached
	}
	body, err := c.send(ctx, connection, http.MethodGet, "field", nil, nil, "")
	if err != nil {
		return ""
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return ""
	}
	id := epicLinkFieldID(doc)
	c.mu.Lock()
	c.epicFields[server] = id
	c.mu.Unlock()
	return id
}

// Comments reads the latest comments of an issue.
func (c *JiraClient) Comments(ctx context.Context, connection models.Connection, key string) ([]models.Comment, error) {
	path, err := issuePath(key, "/comment")
	if err != nil {
		return nil, err
	}
	query := url.Values{"maxResults": {strconv.Itoa(maxComments)}}
	body, err := c.send(ctx, connection, http.MethodGet, path, query, nil, key)
	if err != nil {
		return nil, err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return nil, err
	}
	return commentsFromJSON(c.now, doc), nil
}

// AddComment posts a comment on the issue.
func (c *JiraClient) AddComment(ctx context.Context, connection models.Connection, key string, body string) error {
	path, err := issuePath(key, "/comment")
	if err != nil {
		return err
	}
	payload, err := encodePayload(map[string]any{"body": body})
	if err != nil {
		return err
	}
	_, err = c.send(ctx, connection, http.MethodPost, path, nil, payload, key)
	return err
}

// RemoteLinks reads the web links attached to the issue. Entries without URL are skipped.
func (c *JiraClient) RemoteLinks(ctx context.Context, connection models.Connection, key string) ([]models.RemoteLink, error) {
	path, err := issuePath(key, "/remotelink")
	if err != nil {
		return nil, err
	}
	body, err := c.send(ctx, connection, http.MethodGet, path, nil, nil, key)
	if err != nil {
		return nil, err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return nil, err
	}
	return remoteLinksFromJSON(doc), nil
}

// AddRemoteLink attaches a web link to the issue. The URL is also the globalId, so Jira updates the link when the
// same URL is added twice.
func (c *JiraClient) AddRemoteLink(ctx context.Context, connection models.Connection, key string, linkURL string, title string) error {
	path, err := issuePath(key, "/remotelink")
	if err != nil {
		return err
	}
	payload, err := encodePayload(map[string]any{
		"globalId": linkURL,
		"object":   map[string]any{"url": linkURL, "title": title},
	})
	if err != nil {
		return err
	}
	_, err = c.send(ctx, connection, http.MethodPost, path, nil, payload, key)
	return err
}

// worklogStartedLayout is the timestamp format Jira Server requires for a worklog start.
const worklogStartedLayout = "2006-01-02T15:04:05.000-0700"

// AddWorklog logs time on the issue and returns the id of the created worklog.
func (c *JiraClient) AddWorklog(ctx context.Context, connection models.Connection, key string, worklog models.Worklog) (string, error) {
	path, err := issuePath(key, "/worklog")
	if err != nil {
		return "", err
	}
	payload, err := encodePayload(map[string]any{
		"started":          worklog.Started().Format(worklogStartedLayout),
		"timeSpentSeconds": worklog.TimeSpentSeconds(),
		"comment":          worklog.Comment(),
	})
	if err != nil {
		return "", err
	}
	body, err := c.send(ctx, connection, http.MethodPost, path, nil, payload, key)
	if err != nil {
		return "", err
	}
	// Jira already created the worklog: an unreadable answer must not look like a failure, or the user
	// would log the same time twice. The id is only a convenience, so it stays empty.
	doc, err := decodeDocument(body)
	if err != nil {
		return "", nil //nolint:nilerr // the 2xx answer means the worklog exists; only its id is unknown
	}
	if id := textAt(doc, "/id"); id != nil {
		return *id, nil
	}
	return "", nil
}

// Transitions lists the status changes Jira allows right now for the issue.
func (c *JiraClient) Transitions(ctx context.Context, connection models.Connection, key string) ([]models.Transition, error) {
	path, err := issuePath(key, "/transitions")
	if err != nil {
		return nil, err
	}
	body, err := c.send(ctx, connection, http.MethodGet, path, nil, nil, key)
	if err != nil {
		return nil, err
	}
	doc, err := decodeDocument(body)
	if err != nil {
		return nil, err
	}
	return transitionsFromJSON(doc), nil
}

// Transition moves the issue through one of its allowed transitions.
func (c *JiraClient) Transition(ctx context.Context, connection models.Connection, key string, transitionID string) error {
	path, err := issuePath(key, "/transitions")
	if err != nil {
		return err
	}
	payload, err := encodePayload(map[string]any{"transition": map[string]any{"id": transitionID}})
	if err != nil {
		return err
	}
	_, err = c.send(ctx, connection, http.MethodPost, path, nil, payload, key)
	return err
}

// send performs one request and returns the body of a successful answer. notFoundKey, when set, turns
// a 404 into IssueNotFound for that key.
func (c *JiraClient) send(
	ctx context.Context,
	connection models.Connection,
	method string,
	path string,
	query url.Values,
	payload []byte,
	notFoundKey string,
) ([]byte, error) {
	target := connection.APIURL(path)
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if payload != nil {
		reader = strings.NewReader(string(payload))
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, jiraerrors.Remote(networkMessage(err))
	}
	request.Header.Set("Authorization", "Bearer "+connection.Token())
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.clientFor(connection).Do(request)
	if err != nil {
		return nil, jiraerrors.Remote(describeTransport(err))
	}
	defer func() { _ = response.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	status := response.StatusCode
	if status >= 200 && status < 300 {
		if readErr != nil {
			return nil, jiraerrors.Remote("respuesta no válida: " + networkMessage(readErr))
		}
		return body, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, refused(status, jiraerrors.Unauthorized())
	}
	if status == http.StatusNotFound && notFoundKey != "" {
		return nil, refused(status, jiraerrors.IssueNotFound(notFoundKey))
	}
	detail := errorMessage(body)
	if detail == "" {
		detail = statusText(status)
	}
	return nil, refused(status, jiraerrors.Remote(fmt.Sprintf("HTTP %d: %s", status, detail)))
}

// refused marks an error as a definite refusal when the status is a 4xx; other statuses are returned as they are.
func refused(status int, err error) error {
	if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
		return refusedError{err: err}
	}
	return err
}

func (c *JiraClient) clientFor(connection models.Connection) *http.Client {
	if connection.AcceptInvalidCerts() {
		return c.lenient
	}
	return c.strict
}

// issuePath is the REST path of an issue resource. Keys that are not plain PROJ-123 keys are refused,
// so a crafted key cannot redirect the request to another endpoint.
func issuePath(key string, suffix string) (string, error) {
	if !models.IsValidIssueKey(key) {
		return "", jiraerrors.InvalidIssueKey(key)
	}
	return "issue/" + key + suffix, nil
}

// newHTTPClient applies the timeouts and the redirect policy. A redirect is followed like the Rust
// client did, but the Authorization header is dropped as soon as the origin changes: the token is
// never handed to another server. A write is never redirected to another origin: its body would be sent again.
func newHTTPClient(acceptInvalidCerts bool) *http.Client {
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: connectTimeout}).DialContext,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: connectTimeout,
		// Only the server the user marked as insecure gets this client, never the default one.
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: acceptInvalidCerts},
	}
	return &http.Client{
		Timeout:   requestTimeout,
		Transport: transport,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if len(via) > 0 && request.Method != via[0].Method && via[0].Method == http.MethodPost {
				return errors.New("cannot follow redirect that downgrades POST to " + request.Method)
			}
			if !sameOrigin(request.URL, via[0].URL) {
				// A write carries its approved body: it is never sent to another server, so the redirect is not followed.
				if !isReadMethod(via[0].Method) {
					return http.ErrUseLastResponse
				}
				request.Header.Del("Authorization")
			}
			return nil
		},
	}
}

// isReadMethod reports whether a request method carries no body, so a redirect has nothing of the caller's to send again.
func isReadMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// sameOrigin compares scheme and host (port included).
func sameOrigin(first *url.URL, second *url.URL) bool {
	return strings.EqualFold(first.Scheme, second.Scheme) && strings.EqualFold(first.Host, second.Host)
}

// describeTransport gives the user a short reason for a request that never got an answer.
func describeTransport(err error) string {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "tiempo de espera agotado"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return fmt.Sprintf("no se pudo conectar (%s)", networkMessage(err))
	}
	return networkMessage(err)
}

// networkMessage drops the URL that net/http puts in its errors, so nothing else leaks with it.
func networkMessage(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}

func statusText(status int) string {
	if text := http.StatusText(status); text != "" {
		return fmt.Sprintf("%d %s", status, text)
	}
	return strconv.Itoa(status)
}
