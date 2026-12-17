package application_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
)

type fakePDF struct {
	got string
	err error
}

func (f *fakePDF) Render(_ context.Context, markdown string) ([]byte, error) {
	f.got = markdown
	return []byte("%PDF-fake"), f.err
}

func TestListSummariesReturnsTheStoredFiles(t *testing.T) {
	store := &fakeStore{files: map[string][]byte{"summary-a.md": []byte("x")}}

	got, err := application.NewListSummaries(store).Execute(context.Background())

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "summary-a.md", got[0].Name)
}

func TestReadSummaryReturnsTheMarkdown(t *testing.T) {
	store := &fakeStore{files: map[string][]byte{"summary-a.md": []byte("# A")}}

	got, err := application.NewReadSummary(store).Execute(context.Background(), "summary-a.md")

	require.NoError(t, err)
	assert.Equal(t, "# A", got)
}

func TestConvertToPDFRendersTheStoredMarkdown(t *testing.T) {
	store := &fakeStore{files: map[string][]byte{"summary-a.md": []byte("# A")}}
	renderer := &fakePDF{}

	data, err := application.NewConvertToPDF(store, renderer).Execute(context.Background(), "summary-a.md")

	require.NoError(t, err)
	assert.Equal(t, "%PDF-fake", string(data))
	assert.Equal(t, "# A", renderer.got)
}

func TestConvertToPDFReportsAMissingFileAndRenderFailures(t *testing.T) {
	_, err := application.NewConvertToPDF(&fakeStore{}, &fakePDF{}).Execute(context.Background(), "summary-x.md")
	require.Error(t, err)

	store := &fakeStore{files: map[string][]byte{"summary-a.md": []byte("# A")}}
	_, err = application.NewConvertToPDF(store, &fakePDF{err: errors.New("boom")}).Execute(context.Background(), "summary-a.md")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestPDFNameReplacesTheExtension(t *testing.T) {
	assert.Equal(t, "summary-a.pdf", application.PDFName("summary-a.md"))
}

func TestDeleteSummaryRemovesOnlyTheNamedFile(t *testing.T) {
	store := &fakeStore{files: map[string][]byte{"summary-a.md": []byte("a"), "summary-b.md": []byte("b")}}

	require.NoError(t, application.NewDeleteSummary(store).Execute(context.Background(), "summary-a.md"))

	assert.NotContains(t, store.files, "summary-a.md")
	assert.Contains(t, store.files, "summary-b.md")
}

func TestDeleteSummaryReportsAMissingFile(t *testing.T) {
	err := application.NewDeleteSummary(&fakeStore{}).Execute(context.Background(), "summary-x.md")

	require.ErrorIs(t, err, fs.ErrNotExist)
}
