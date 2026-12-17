package application

import (
	"context"
	"fmt"
	"strings"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// ListSummaries lists the generated summaries, newest first.
type ListSummaries struct {
	store outbound.SummaryStore
}

// NewListSummaries builds the use case.
func NewListSummaries(store outbound.SummaryStore) *ListSummaries {
	return &ListSummaries{store: store}
}

// Execute returns the stored summaries.
func (u *ListSummaries) Execute(ctx context.Context) ([]outbound.StoredSummary, error) {
	list, err := u.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list summaries: %w", err)
	}
	return list, nil
}

// ReadSummary reads the Markdown of one summary.
type ReadSummary struct {
	store outbound.SummaryStore
}

// NewReadSummary builds the use case.
func NewReadSummary(store outbound.SummaryStore) *ReadSummary {
	return &ReadSummary{store: store}
}

// Execute returns the Markdown of the named summary.
func (u *ReadSummary) Execute(ctx context.Context, name string) (string, error) {
	data, err := u.store.Read(ctx, name)
	if err != nil {
		return "", fmt.Errorf("read summary: %w", err)
	}
	return string(data), nil
}

// DeleteSummary removes a generated summary.
type DeleteSummary struct {
	store outbound.SummaryStore
}

// NewDeleteSummary builds the use case.
func NewDeleteSummary(store outbound.SummaryStore) *DeleteSummary {
	return &DeleteSummary{store: store}
}

// Execute deletes the named summary.
func (u *DeleteSummary) Execute(ctx context.Context, name string) error {
	if err := u.store.Delete(ctx, name); err != nil {
		return fmt.Errorf("delete summary: %w", err)
	}
	return nil
}

// ConvertToPDF turns a stored summary into a PDF, which the interface shows.
type ConvertToPDF struct {
	store    outbound.SummaryStore
	renderer outbound.PDFRenderer
}

// NewConvertToPDF builds the use case.
func NewConvertToPDF(store outbound.SummaryStore, renderer outbound.PDFRenderer) *ConvertToPDF {
	return &ConvertToPDF{store: store, renderer: renderer}
}

// Execute returns the PDF of the named summary. The Markdown file stays the source of truth: the PDF is built
// from it on every call and is never stored.
func (u *ConvertToPDF) Execute(ctx context.Context, name string) ([]byte, error) {
	data, err := u.store.Read(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("read summary: %w", err)
	}
	pdf, err := u.renderer.Render(ctx, string(data))
	if err != nil {
		return nil, fmt.Errorf("convert summary to pdf: %w", err)
	}
	return pdf, nil
}

// PDFName is the download name of the PDF of a summary file.
func PDFName(name string) string {
	return strings.TrimSuffix(name, ".md") + ".pdf"
}
