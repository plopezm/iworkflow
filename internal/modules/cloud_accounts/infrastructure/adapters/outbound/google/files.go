package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext"
)

const (
	driveFiles   = "/drive/v3/files"
	driveUploads = "/upload/drive/v3/files"
	driveFields  = "id,name,mimeType,size,modifiedTime"
	// driveNotTrashed is the filter every search keeps, so trashed files never reach the model.
	driveNotTrashed = "trashed = false"
	driveGooglePfx  = "application/vnd.google-apps."
)

// googleExports maps the Google document types that have a text form to the export format used for them.
var googleExports = map[string]string{
	"application/vnd.google-apps.document":     "text/plain",
	"application/vnd.google-apps.spreadsheet":  "text/csv",
	"application/vnd.google-apps.presentation": "text/plain",
}

type drive struct {
	api apiClient
}

// NewFiles returns the Drive of the account behind client. An empty baseURL means https://www.googleapis.com.
func NewFiles(client *http.Client, baseURL string) outbound.Files {
	return &drive{api: newAPIClient(client, baseURL, driveDefaultBaseURL)}
}

func (d *drive) Search(ctx context.Context, query string, limit int) ([]models.FileSummary, error) {
	values := url.Values{}
	values.Set("q", driveQuery(query))
	values.Set("pageSize", strconv.Itoa(clampLimit(limit, models.MaxSearchResults)))
	if strings.TrimSpace(query) == "" {
		// Drive rejects orderBy together with a fullText query, so only the unfiltered listing is ordered.
		values.Set("orderBy", "modifiedTime desc")
	}
	values.Set("fields", "files("+driveFields+")")
	data, err := d.api.call(ctx, http.MethodGet, driveFiles, values, "", nil, maxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("drive search: %w", mapLimit(err))
	}
	var list struct {
		Files []driveFile `json:"files"`
	}
	if err := decodeJSON(data, &list); err != nil {
		return nil, fmt.Errorf("drive search: %w", err)
	}
	summaries := make([]models.FileSummary, 0, len(list.Files))
	for _, file := range list.Files {
		summaries = append(summaries, file.summary())
	}
	return summaries, nil
}

func (d *drive) ReadText(ctx context.Context, id string) (models.FileContent, error) {
	escaped, err := pathID(id)
	if err != nil {
		return models.FileContent{}, fmt.Errorf("drive read: %w", err)
	}
	meta, err := d.metadata(ctx, escaped)
	if err != nil {
		return models.FileContent{}, fmt.Errorf("drive read: %w", err)
	}
	summary := meta.summary()
	if doctext.Supported(summary.MIMEType) {
		return d.readDocument(ctx, escaped, summary)
	}
	// Google documents report their storage size, so only the export call enforces the cap for them.
	if !strings.HasPrefix(summary.MIMEType, driveGooglePfx) && summary.Size > int64(models.MaxTextBytes) {
		return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrTooLarge)
	}

	var data []byte
	if strings.HasPrefix(summary.MIMEType, driveGooglePfx) {
		exportType, ok := googleExports[summary.MIMEType]
		if !ok {
			return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrNotText)
		}
		data, err = d.api.call(ctx, http.MethodGet, driveFiles+"/"+escaped+"/export",
			url.Values{"mimeType": {exportType}}, "", nil, int64(models.MaxTextBytes))
	} else {
		data, err = d.api.call(ctx, http.MethodGet, driveFiles+"/"+escaped,
			url.Values{"alt": {"media"}}, "", nil, int64(models.MaxTextBytes))
	}
	if err != nil {
		if errors.Is(err, errOverLimit) {
			return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrTooLarge)
		}
		return models.FileContent{}, fmt.Errorf("drive read: %w", err)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrNotText)
	}
	return models.FileContent{FileSummary: summary, Text: string(data)}, nil
}

// readDocument downloads a .docx or PDF file and returns the text it holds. The file is capped at the document limit,
// before and during the download, and the text at models.MaxTextBytes.
func (d *drive) readDocument(ctx context.Context, escaped string, summary models.FileSummary) (models.FileContent, error) {
	if summary.Size > int64(doctext.MaxFileBytes) {
		return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrTooLarge)
	}
	data, err := d.api.call(ctx, http.MethodGet, driveFiles+"/"+escaped,
		url.Values{"alt": {"media"}}, "", nil, int64(doctext.MaxFileBytes))
	if err != nil {
		if errors.Is(err, errOverLimit) {
			return models.FileContent{}, fmt.Errorf("drive read: %w", cerrors.ErrTooLarge)
		}
		return models.FileContent{}, fmt.Errorf("drive read: %w", err)
	}
	text, err := doctext.Extract(ctx, summary.MIMEType, data)
	if err != nil {
		return models.FileContent{}, fmt.Errorf("drive read: %w", err)
	}
	return models.FileContent{FileSummary: summary, Text: text}, nil
}

// metadata fetches the summary fields of one file. The escaped id is already a single path segment.
func (d *drive) metadata(ctx context.Context, escaped string) (driveFile, error) {
	data, err := d.api.call(ctx, http.MethodGet, driveFiles+"/"+escaped, url.Values{"fields": {driveFields}}, "", nil, maxResponseBytes)
	if err != nil {
		return driveFile{}, mapLimit(err)
	}
	var file driveFile
	if err := decodeJSON(data, &file); err != nil {
		return driveFile{}, err
	}
	if file.ID == "" {
		return driveFile{}, fmt.Errorf("%w: no file id", cerrors.ErrProvider)
	}
	return file, nil
}

// Upload creates a new file in the root of the drive. It is always a create, so it never overwrites a file.
func (d *drive) Upload(ctx context.Context, file models.NewFile) (models.FileSummary, error) {
	metadata, err := json.Marshal(map[string]string{"name": file.Name(), "mimeType": "text/plain"})
	if err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	metaPart, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	if err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}
	if _, err := metaPart.Write(metadata); err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}
	contentPart, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=UTF-8"}})
	if err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}
	if _, err := contentPart.Write([]byte(file.Content())); err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}
	if err := writer.Close(); err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", cerrors.ErrProvider)
	}

	query := url.Values{"uploadType": {"multipart"}, "fields": {driveFields}}
	contentType := "multipart/related; boundary=" + writer.Boundary()
	data, err := d.api.call(ctx, http.MethodPost, driveUploads, query, contentType, body.Bytes(), maxResponseBytes)
	if err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", mapLimit(err))
	}
	var created driveFile
	if err := decodeJSON(data, &created); err != nil {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w", err)
	}
	if created.ID == "" {
		return models.FileSummary{}, fmt.Errorf("drive upload: %w: no file id", cerrors.ErrProvider)
	}
	return created.summary(), nil
}

// driveQuery builds the Drive query for a search. User text is a quoted literal with ' and \ escaped, so it cannot
// add clauses; an empty query lists every file that is not trashed.
func driveQuery(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return driveNotTrashed
	}
	literal := driveLiteral.Replace(q)
	return fmt.Sprintf("(name contains '%[1]s' or fullText contains '%[1]s') and %[2]s", literal, driveNotTrashed)
}

// driveLiteral escapes the two characters that end a quoted Drive string literal.
var driveLiteral = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

// driveFile is the subset of a Drive file the adapter reads.
type driveFile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MIMEType     string `json:"mimeType"`
	Size         string `json:"size"`
	ModifiedTime string `json:"modifiedTime"`
}

func (f driveFile) summary() models.FileSummary {
	size, err := strconv.ParseInt(f.Size, 10, 64)
	if err != nil {
		size = 0
	}
	modified, err := time.Parse(time.RFC3339, f.ModifiedTime)
	if err != nil {
		modified = time.Time{}
	}
	return models.FileSummary{
		ID:       f.ID,
		Name:     f.Name,
		MIMEType: f.MIMEType,
		Size:     size,
		Modified: modified.UTC(),
	}
}
