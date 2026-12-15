// Package pdf converts the summary Markdown into a PDF document without cgo.
package pdf

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/go-pdf/fpdf"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	pageMarginMM = 18.0
	fontFamily   = "Helvetica"
	lineHeightMM = 5.5
)

var linkLine = regexp.MustCompile(`^\[([^\]]*)\]\(([^)\s]+)\)$`)

// Renderer builds PDFs with the built-in Helvetica font. Characters outside Latin-1 and the Windows-1252
// additions are shown as "?", because the built-in fonts cannot draw them.
type Renderer struct{}

var _ outbound.PDFRenderer = (*Renderer)(nil)

// NewRenderer builds a renderer.
func NewRenderer() *Renderer {
	return &Renderer{}
}

// Render converts the Markdown the module generates: three heading levels, link lines, italic notes and
// paragraphs. Anything else is drawn as paragraph text.
func (r *Renderer) Render(ctx context.Context, markdown string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("render pdf: %w", err)
	}
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetMargins(pageMarginMM, pageMarginMM, pageMarginMM)
	doc.SetAutoPageBreak(true, pageMarginMM)
	doc.SetCompression(false)
	doc.SetTitle("Work summary", true)
	translate := doc.UnicodeTranslatorFromDescriptor("")
	doc.AddPage()

	for _, block := range blocks(markdown) {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("render pdf: %w", err)
		}
		drawBlock(doc, block, translate)
	}

	var out bytes.Buffer
	if err := doc.Output(&out); err != nil {
		return nil, fmt.Errorf("write pdf: %w", err)
	}
	return out.Bytes(), nil
}

type block struct {
	level int // 1-3 for headings, 0 for the rest
	text  string
	url   string
	muted bool
}

func blocks(markdown string) []block {
	var result []block
	var paragraph []string
	flush := func() {
		if len(paragraph) > 0 {
			result = append(result, block{text: strings.Join(paragraph, " ")})
			paragraph = nil
		}
	}
	for _, raw := range strings.Split(markdown, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "### "):
			flush()
			result = append(result, block{level: 3, text: strings.TrimPrefix(line, "### ")})
		case strings.HasPrefix(line, "## "):
			flush()
			result = append(result, block{level: 2, text: strings.TrimPrefix(line, "## ")})
		case strings.HasPrefix(line, "# "):
			flush()
			result = append(result, block{level: 1, text: strings.TrimPrefix(line, "# ")})
		case linkLine.MatchString(line):
			flush()
			match := linkLine.FindStringSubmatch(line)
			result = append(result, block{text: match[1], url: match[2]})
		case strings.HasPrefix(line, "_") && strings.HasSuffix(line, "_") && len(line) > 2:
			flush()
			result = append(result, block{text: strings.Trim(line, "_"), muted: true})
		default:
			paragraph = append(paragraph, line)
		}
	}
	flush()
	return result
}

func drawBlock(doc *fpdf.Fpdf, b block, translate func(string) string) {
	text := translate(b.text)
	switch {
	case b.level == 1:
		doc.SetFont(fontFamily, "B", 20)
		doc.MultiCell(0, 9, text, "", "L", false)
		doc.Ln(2)
	case b.level == 2:
		doc.Ln(3)
		doc.SetFont(fontFamily, "B", 15)
		doc.MultiCell(0, 7, text, "B", "L", false)
		doc.Ln(2)
	case b.level == 3:
		doc.Ln(2)
		doc.SetFont(fontFamily, "B", 12)
		doc.MultiCell(0, 6, text, "", "L", false)
		doc.Ln(1)
	case b.url != "":
		doc.SetFont(fontFamily, "U", 10.5)
		doc.SetTextColor(0, 0, 200)
		// The cell itself is the link target.
		doc.CellFormat(0, lineHeightMM, text, "", 1, "L", false, 0, b.url)
		doc.SetTextColor(0, 0, 0)
		doc.Ln(2)
	case b.muted:
		doc.SetFont(fontFamily, "I", 10.5)
		doc.SetTextColor(110, 110, 110)
		doc.MultiCell(0, lineHeightMM, text, "", "L", false)
		doc.SetTextColor(0, 0, 0)
		doc.Ln(2)
	default:
		doc.SetFont(fontFamily, "", 10.5)
		doc.MultiCell(0, lineHeightMM, text, "", "L", false)
		doc.Ln(2)
	}
}
