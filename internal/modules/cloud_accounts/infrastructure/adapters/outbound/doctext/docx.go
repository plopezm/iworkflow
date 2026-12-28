package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

const (
	// docxBody is the archive part with the text of a .docx document.
	docxBody = "word/document.xml"
	// nsWord is the WordprocessingML namespace of the body elements read here.
	nsWord = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
)

// readDocx writes the text of the body of a .docx archive to out: the runs of text, with tabs and breaks, and one line
// per paragraph. Only the body is read, so headers, footers and notes are not part of the text.
func readDocx(ctx context.Context, data []byte, out *sink) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return notText("the archive cannot be opened")
	}
	if len(archive.File) > maxArchiveEntries {
		return notText("the archive has too many entries")
	}
	entry := findEntry(archive, docxBody)
	if entry == nil {
		return notText("the document has no body")
	}
	rc, err := entry.Open()
	if err != nil {
		return notText("the body cannot be opened")
	}
	defer func() { _ = rc.Close() }() // a read error already ended the walk; the close changes nothing

	// The limit reader is one byte past the budget, so an over-budget body is seen as more than the budget.
	counted := &countingReader{r: io.LimitReader(rc, maxInflatedBytes+1)}
	walkErr := walkBody(ctx, counted, out)
	if counted.n > maxInflatedBytes {
		return fmt.Errorf("%w: the document inflates past %d bytes", cerrors.ErrTooLarge, maxInflatedBytes)
	}
	return walkErr
}

// findEntry returns the first archive entry with the given name, or nil.
func findEntry(archive *zip.Reader, name string) *zip.File {
	for _, f := range archive.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err //nolint:wrapcheck // io.Reader callers compare the error with io.EOF, so it passes through unchanged
}

// walkBody reads the XML of a document body and writes its text to out. Markup outside the w: text, tab, break and
// paragraph elements is skipped. The XML decoder expands no entities beyond the predefined ones, so nothing here
// can grow past the byte budget of the caller.
func walkBody(ctx context.Context, r io.Reader, out *sink) error {
	dec := xml.NewDecoder(r)
	depth := 0
	inText := false
	runs := 0  // open w:r elements: a tab is text only inside a run
	props := 0 // open w:pPr elements: their tab stops are layout, not text
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("request stopped: %w", err)
		}
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return notText("the document XML cannot be parsed")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > maxXMLDepth {
				return notText("the document XML is nested too deeply")
			}
			if t.Name.Space != nsWord {
				continue
			}
			switch t.Name.Local {
			case "r":
				runs++
			case "pPr":
				props++
			case "t":
				inText = true
			case "tab":
				// A tab stop is defined in the paragraph properties; only a tab of a run is text.
				if runs > 0 && props == 0 {
					if err := out.add("\t"); err != nil {
						return err
					}
				}
			case "br", "cr":
				if err := out.add("\n"); err != nil {
					return err
				}
			}
		case xml.EndElement:
			depth--
			if t.Name.Space != nsWord {
				continue
			}
			switch t.Name.Local {
			case "r":
				runs--
			case "pPr":
				props--
			case "t":
				inText = false
			case "p":
				if err := out.add("\n"); err != nil {
					return err
				}
			}
		case xml.CharData:
			if inText {
				if err := out.add(string(t)); err != nil {
					return err
				}
			}
		}
	}
}
