package msgraph

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext"
)

const driveFields = "id,name,file,size,lastModifiedDateTime"
const drivePageSize = 200 // fixed page size of drive listings and searches, whatever the caller's limit
const maxSearchPages = 25 // bounds the pages one search requests, so folders cannot crawl a whole drive

// files implements outbound.Files over the OneDrive API of Microsoft Graph.
type files struct {
	api        api
	downloader *http.Client
}

// NewFiles returns the OneDrive of the account behind client. An empty baseURL means the public Graph endpoint.
func NewFiles(client *http.Client, baseURL string) outbound.Files {
	return newFiles(client, baseURL, &http.Client{Timeout: downloadTimeout})
}

// newFiles takes the plain client used for pre-authenticated download URLs. It is a copy that never follows redirects.
func newFiles(client *http.Client, baseURL string, downloader *http.Client) outbound.Files {
	plain := *downloader
	plain.CheckRedirect = refuseRedirects
	return files{api: newAPI(client, baseURL), downloader: &plain}
}

type fileFacet struct {
	MimeType string `json:"mimeType"`
}

type driveItem struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	Size                 int64      `json:"size"`
	LastModifiedDateTime string     `json:"lastModifiedDateTime"`
	File                 *fileFacet `json:"file"`
}

func (d driveItem) summary() models.FileSummary {
	mime := ""
	if d.File != nil {
		mime = d.File.MimeType
	}
	return models.FileSummary{
		ID:       d.ID,
		Name:     d.Name,
		MIMEType: mime,
		Size:     d.Size,
		Modified: parseTime(d.LastModifiedDateTime),
	}
}

func (f files) Search(ctx context.Context, query string, limit int) ([]models.FileSummary, error) {
	values := url.Values{}
	values.Set("$top", strconv.Itoa(drivePageSize))
	values.Set("$select", driveFields)

	path := "/me/drive/root/children"
	if term := strings.TrimSpace(query); term != "" {
		// The term is an OData string literal: a single quote is doubled, then the literal is path-encoded.
		path = "/me/drive/root/search(q='" + url.PathEscape(strings.ReplaceAll(term, "'", "''")) + "')"
	} else {
		values.Set("$orderby", "lastModifiedDateTime desc")
	}

	want := clampLimit(limit)
	out := make([]models.FileSummary, 0, want)
	c := call{method: http.MethodGet, path: path, query: values}
	for range maxSearchPages {
		var page struct {
			Value    []driveItem `json:"value"`
			NextLink string      `json:"@odata.nextLink"`
		}
		c.out = &page
		if err := f.api.exec(ctx, c); err != nil {
			return nil, err
		}
		for _, item := range page.Value {
			if item.File == nil {
				continue // folders are not files
			}
			out = append(out, item.summary())
			if len(out) == want {
				return out, nil
			}
		}
		if page.NextLink == "" {
			return out, nil
		}
		next, err := f.api.nextPage(page.NextLink)
		if err != nil {
			return nil, err
		}
		c = call{method: http.MethodGet, next: next}
	}
	return nil, fmt.Errorf("%w: the search was cut short after %d pages", cerrors.ErrProvider, maxSearchPages)
}

// nextPage accepts a server-given next link only when it is https on the configured Graph host (it gets the credential).
func (a api) nextPage(link string) (string, error) {
	base, baseErr := url.Parse(a.base)
	next, linkErr := url.Parse(link)
	if baseErr != nil || linkErr != nil || next.Scheme != "https" || !strings.EqualFold(next.Host, base.Host) || next.User != nil {
		return "", fmt.Errorf("%w: the next page is not on the Graph host", cerrors.ErrProvider)
	}
	return next.String(), nil
}

func (f files) ReadText(ctx context.Context, id string) (models.FileContent, error) {
	if id == "" {
		return models.FileContent{}, fmt.Errorf("%w: empty file id", cerrors.ErrNotFound)
	}
	var item driveItem
	err := f.api.exec(ctx, call{
		method: http.MethodGet,
		path:   itemPath(id),
		query:  url.Values{"$select": {driveFields}},
		out:    &item,
	})
	if err != nil {
		return models.FileContent{}, err
	}
	if item.File == nil {
		return models.FileContent{}, fmt.Errorf("%w: it is not a file", cerrors.ErrNotText)
	}
	summary := item.summary()
	if doctext.Supported(summary.MIMEType) {
		return f.readDocument(ctx, id, summary)
	}
	if !textMIMEType(summary.MIMEType) {
		return models.FileContent{}, cerrors.ErrNotText
	}
	if summary.Size > int64(models.MaxTextBytes) {
		return models.FileContent{}, fmt.Errorf("%w: the file exceeds %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	}
	data, err := f.download(ctx, id, int64(models.MaxTextBytes))
	if err != nil {
		return models.FileContent{}, err
	}
	if !isText(data) {
		return models.FileContent{}, cerrors.ErrNotText
	}
	return models.FileContent{FileSummary: summary, Text: string(data)}, nil
}

// readDocument downloads a .docx or PDF file and returns the text it holds. The file is capped at the document limit,
// before and during the download, and the text at models.MaxTextBytes.
func (f files) readDocument(ctx context.Context, id string, summary models.FileSummary) (models.FileContent, error) {
	if summary.Size > int64(doctext.MaxFileBytes) {
		return models.FileContent{}, fmt.Errorf("%w: the file exceeds %d bytes", cerrors.ErrTooLarge, doctext.MaxFileBytes)
	}
	data, err := f.download(ctx, id, int64(doctext.MaxFileBytes))
	if err != nil {
		return models.FileContent{}, err
	}
	text, err := doctext.Extract(ctx, summary.MIMEType, data)
	if err != nil {
		return models.FileContent{}, fmt.Errorf("read document: %w", err)
	}
	return models.FileContent{FileSummary: summary, Text: text}, nil
}

// Upload creates the file with conflictBehavior=fail, so an existing file is never replaced.
func (f files) Upload(ctx context.Context, file models.NewFile) (models.FileSummary, error) {
	var created driveItem
	err := f.api.exec(ctx, call{
		method:   http.MethodPut,
		path:     "/me/drive/root:/" + url.PathEscape(file.Name()) + ":/content",
		query:    url.Values{"@microsoft.graph.conflictBehavior": {"fail"}},
		body:     []byte(file.Content()),
		header:   http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		conflict: fmt.Errorf("%w: a file named %q already exists", cerrors.ErrInvalidFile, file.Name()),
		out:      &created,
	})
	if err != nil {
		return models.FileSummary{}, err
	}
	return created.summary(), nil
}

// download fetches the content through the authenticated client, reading at most limit bytes. A redirect to the
// pre-authenticated host is followed by the plain downloader instead, so the credential never leaves the Graph host.
func (f files) download(ctx context.Context, id string, limit int64) ([]byte, error) {
	resp, err := f.api.send(ctx, f.api.client, call{method: http.MethodGet, path: itemPath(id) + "/content"})
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() // the close error changes nothing once the body was read
	defer discard(resp.Body)
	if !isRedirect(resp.StatusCode) {
		if err := checkStatus(resp.StatusCode, nil); err != nil {
			return nil, err
		}
		return readBounded(resp.Body, limit)
	}
	target, err := preauthTarget(resp.Header.Get("Location"), resp.Request.URL)
	if err != nil {
		return nil, err
	}
	return f.fetchPreauth(ctx, target, limit)
}

func (f files) fetchPreauth(ctx context.Context, target string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: building the download", cerrors.ErrProvider)
	}
	resp, err := f.downloader.Do(req)
	if err != nil {
		return nil, providerError(err)
	}
	defer func() { _ = resp.Body.Close() }() // the close error changes nothing once the body was read
	defer discard(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: the download returned HTTP %d", cerrors.ErrProvider, resp.StatusCode)
	}
	return readBounded(resp.Body, limit)
}

// preauthTarget resolves a redirect location and refuses anything that is not https with no embedded credentials.
// The location itself is never put in an error: it can carry a temporary token.
func preauthTarget(location string, from *url.URL) (string, error) {
	if location == "" {
		return "", fmt.Errorf("%w: the download has no location", cerrors.ErrProvider)
	}
	target, err := from.Parse(location)
	if err != nil {
		return "", fmt.Errorf("%w: the download location is invalid", cerrors.ErrProvider)
	}
	if target.Scheme != "https" || target.Host == "" || target.User != nil {
		return "", fmt.Errorf("%w: the download location is not https", cerrors.ErrProvider)
	}
	return target.String(), nil
}

func itemPath(id string) string {
	return "/me/drive/items/" + url.PathEscape(id)
}

func isRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

// textMIMEType says whether a declared type can hold text. An empty type defers to the content check.
func textMIMEType(mime string) bool {
	if mime == "" {
		return true
	}
	base := strings.ToLower(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]))
	switch {
	case strings.HasPrefix(base, "text/"):
		return true
	case strings.HasSuffix(base, "+json"), strings.HasSuffix(base, "+xml"):
		return true
	}
	switch base {
	case "application/json", "application/xml", "application/javascript", "application/x-yaml",
		"application/yaml", "application/csv", "application/markdown", "application/sql",
		"application/x-sh", "application/toml", "application/x-ndjson":
		return true
	default:
		return false
	}
}

// isText accepts valid UTF-8 without NUL bytes, the shape of text files.
func isText(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}
