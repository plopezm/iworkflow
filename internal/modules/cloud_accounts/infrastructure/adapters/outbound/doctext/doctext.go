// Package doctext extracts the text of document files (.docx and PDF) for the cloud accounts file adapters. The input is
// untrusted: the file is capped before it is parsed, the decompressed and the parsed structure are capped while they
// are read, parser panics become a domain error, and the text is never larger than models.MaxTextBytes.
package doctext

import (
	"context"
	"fmt"
	"strings"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

const (
	// MaxFileBytes caps a document file, as downloaded, before it is parsed.
	MaxFileBytes = 10 << 20
	// maxInflatedBytes caps the bytes inflated from the body part of a .docx archive: the zip-bomb budget.
	maxInflatedBytes = 32 << 20
	// maxArchiveEntries caps the entries of a .docx archive, which are only listed to find the body.
	maxArchiveEntries = 4096
	// maxXMLDepth caps the element nesting of a .docx body.
	maxXMLDepth = 512
	// maxPDFPages caps the pages read from a PDF.
	maxPDFPages = 2000
	// maxPDFOperators caps the content operators read from all the pages of a PDF, so an empty stream cannot run long.
	maxPDFOperators = 4 << 20

	mimeDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	mimePDF  = "application/pdf"
)

// stop ends a parse early from inside a callback that cannot return an error. Its err is what the caller sees.
type stop struct{ err error }

// Supported reports whether the MIME type is a document this package extracts.
func Supported(mimeType string) bool {
	switch normalize(mimeType) {
	case mimeDocx, mimePDF:
		return true
	default:
		return false
	}
}

// Extract returns the text of a document of the given MIME type, trimmed. It fails with errors.ErrNotText when the file
// is not a readable document of that type or has no text, with errors.ErrTooLarge when a limit is passed, and with the
// context error when ctx is done. The error never carries the content of the document.
func Extract(ctx context.Context, mimeType string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("request stopped: %w", err)
	}
	if !Supported(mimeType) {
		return "", notText("no reader for this type")
	}
	if len(data) > MaxFileBytes {
		return "", fmt.Errorf("%w: the document exceeds %d bytes", cerrors.ErrTooLarge, MaxFileBytes)
	}
	text, err := guarded(func() (string, error) {
		out := &sink{}
		var readErr error
		if normalize(mimeType) == mimeDocx {
			readErr = readDocx(ctx, data, out)
		} else {
			readErr = readPDF(ctx, data, out)
		}
		if readErr != nil {
			return "", readErr
		}
		return out.result()
	})
	if err != nil {
		return "", err
	}
	return text, nil
}

// guarded runs a parser and converts its panics: a stop carries its own error, any other panic means the file is
// malformed for the parser and is reported as not text. The panic value never reaches the caller.
func guarded(parse func() (string, error)) (text string, err error) {
	defer func() {
		if r := recover(); r != nil {
			text = ""
			if s, ok := r.(stop); ok {
				err = s.err
				return
			}
			err = notText("the document is malformed")
		}
	}()
	return parse()
}

// normalize lower-cases a MIME type and drops its parameters.
func normalize(mimeType string) string {
	base, _, _ := strings.Cut(mimeType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// notText is the error of a file that has no text this package can read.
func notText(reason string) error {
	return fmt.Errorf("%w: %s", cerrors.ErrNotText, reason)
}

// sink collects the text of a document up to models.MaxTextBytes.
type sink struct {
	b strings.Builder
}

// add appends text, or fails with ErrTooLarge when the text would pass the cap.
func (s *sink) add(text string) error {
	if s.b.Len()+len(text) > models.MaxTextBytes {
		return fmt.Errorf("%w: the text exceeds %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	}
	s.b.WriteString(text)
	return nil
}

// result returns the collected text as valid UTF-8 without NUL bytes, trimmed. It fails with ErrNotText when nothing
// is left, and with ErrTooLarge when the repair of invalid bytes grows the text past the cap.
func (s *sink) result() (string, error) {
	text := strings.ToValidUTF8(strings.ReplaceAll(s.b.String(), "\x00", ""), "�")
	if len(text) > models.MaxTextBytes {
		return "", fmt.Errorf("%w: the text exceeds %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", notText("the document has no text")
	}
	return text, nil
}
