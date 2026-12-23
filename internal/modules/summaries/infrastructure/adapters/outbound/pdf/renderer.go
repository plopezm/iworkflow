// Package pdf converts the summary Markdown into a PDF document without cgo.
package pdf

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

const (
	pageMarginMM = 18.0
	fontFamily   = "Helvetica"
	lineHeightMM = 5.5

	pageWidthMM  = 210.0
	pageHeightMM = 297.0
	bannerMM     = 38.0
	// dateColumnMM is the width of the column on the left that holds the completion date of a task.
	dateColumnMM = 30.0
	ruleOffsetMM = 27.5
	// keepWithNextMM is the room a heading needs under it, or it moves to the next page.
	keepWithNextMM = 32.0
)

type rgb struct{ r, g, b int }

var (
	colorInk    = rgb{30, 41, 59}
	colorBody   = rgb{55, 65, 81}
	colorMuted  = rgb{120, 130, 145}
	colorAccent = rgb{79, 70, 229}
	colorRule   = rgb{226, 232, 240}
	colorLink   = rgb{37, 99, 235}
	colorWhite  = rgb{255, 255, 255}
	colorSubtle = rgb{199, 210, 254}
)

var months = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

var linkLine = regexp.MustCompile(`^\[([^\]]*)\]\(([^)\s]+)\)$`)

// Renderer builds PDFs with the built-in Helvetica font. Characters outside Latin-1 and the Windows-1252
// additions are shown as "?", because the built-in fonts cannot draw them.
type Renderer struct{}

var _ outbound.PDFRenderer = (*Renderer)(nil)

// NewRenderer builds a renderer.
func NewRenderer() *Renderer {
	return &Renderer{}
}

// Render converts the Markdown the module generates: a title with its range, workspace headings, task headings
// with their completion date, link lines, italic notes and paragraphs. Anything else is drawn as paragraph text.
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
	doc.SetFooterFunc(func() {
		doc.SetY(-12)
		setColor(doc, colorMuted)
		doc.SetFont(fontFamily, "", 8)
		doc.CellFormat(0, 5, fmt.Sprintf("Work summary  -  %d", doc.PageNo()), "", 0, "C", false, 0, "")
	})
	doc.AddPage()

	p := &painter{doc: doc, translate: translate}
	for _, block := range blocks(markdown) {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("render pdf: %w", err)
		}
		p.draw(block)
	}
	p.closeTask()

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
	// sub is the line under the title (level 1); tag is the status line under a task heading (level 3).
	sub      string
	tag      string
	finished bool
}

func blocks(markdown string) []block {
	var result []block
	var paragraph []string
	last := func() *block {
		if len(result) == 0 {
			return nil
		}
		return &result[len(result)-1]
	}
	flush := func() {
		if len(paragraph) == 0 {
			return
		}
		text := strings.Join(paragraph, " ")
		paragraph = nil
		if prev := last(); prev != nil && prev.level == 1 && prev.sub == "" {
			prev.sub = text
			return
		}
		result = append(result, block{text: text})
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
		case isTaskTag(line, last()):
			flush()
			prev := last()
			prev.finished = strings.HasPrefix(line, "Finished: ")
			prev.tag = line[strings.Index(line, ": ")+2:]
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

// isTaskTag reports whether the line is the "Finished:" or "Status:" line right under a task heading.
func isTaskTag(line string, prev *block) bool {
	if prev == nil || prev.level != 3 || prev.tag != "" {
		return false
	}
	return strings.HasPrefix(line, "Finished: ") || strings.HasPrefix(line, "Status: ")
}

// painter draws the blocks one after another and remembers the task it is in, to draw the rule beside it.
type painter struct {
	doc       *fpdf.Fpdf
	translate func(string) string
	inTask    bool
	taskTop   float64
	taskPage  int
}

func setColor(doc *fpdf.Fpdf, c rgb) { doc.SetTextColor(c.r, c.g, c.b) }

func (p *painter) indent(mm float64) {
	p.doc.SetLeftMargin(mm)
	p.doc.SetX(mm)
}

// closeTask draws the thin rule that runs beside a task, when the task fits in one page, and restores the margin.
func (p *painter) closeTask() {
	if p.inTask && p.doc.PageNo() == p.taskPage {
		bottom := p.doc.GetY() - 2
		if bottom > p.taskTop {
			p.doc.SetDrawColor(colorRule.r, colorRule.g, colorRule.b)
			p.doc.SetLineWidth(0.5)
			p.doc.Line(pageMarginMM+ruleOffsetMM, p.taskTop, pageMarginMM+ruleOffsetMM, bottom)
		}
	}
	p.inTask = false
	p.indent(pageMarginMM)
}

// room starts a new page when less than mm is left on this one.
func (p *painter) room(mm float64) {
	if p.doc.GetY() > pageHeightMM-pageMarginMM-mm {
		p.doc.AddPage()
	}
}

func (p *painter) draw(b block) {
	doc := p.doc
	text := p.translate(b.text)
	if b.level > 0 {
		p.closeTask()
	}
	switch {
	case b.level == 1:
		p.banner(text, p.translate(b.sub))
	case b.level == 2:
		p.room(keepWithNextMM + 10)
		doc.Ln(5)
		y := doc.GetY()
		doc.SetFillColor(colorAccent.r, colorAccent.g, colorAccent.b)
		doc.Rect(pageMarginMM, y+0.5, 1.6, 7, "F")
		doc.SetXY(pageMarginMM+5, y)
		doc.SetFont(fontFamily, "B", 14)
		setColor(doc, colorInk)
		doc.MultiCell(0, 8, text, "", "L", false)
		doc.SetDrawColor(colorRule.r, colorRule.g, colorRule.b)
		doc.SetLineWidth(0.3)
		doc.Line(pageMarginMM, doc.GetY()+1, pageWidthMM-pageMarginMM, doc.GetY()+1)
		p.indent(pageMarginMM)
		doc.Ln(5)
	case b.level == 3:
		p.task(b, text)
	case b.url != "":
		doc.SetFont(fontFamily, "U", 10)
		setColor(doc, colorLink)
		// The cell itself is the link target.
		doc.CellFormat(0, lineHeightMM, text, "", 1, "L", false, 0, b.url)
		doc.Ln(1.5)
	case b.muted:
		doc.SetFont(fontFamily, "I", 10)
		setColor(doc, colorMuted)
		doc.MultiCell(0, lineHeightMM, text, "", "L", false)
		doc.Ln(2)
	default:
		p.paragraph(text)
	}
}

// banner draws the colored band with the title and the range of the summary.
func (p *painter) banner(title string, sub string) {
	doc := p.doc
	doc.SetFillColor(colorInk.r, colorInk.g, colorInk.b)
	doc.Rect(0, 0, pageWidthMM, bannerMM, "F")
	doc.SetFillColor(colorAccent.r, colorAccent.g, colorAccent.b)
	doc.Rect(0, bannerMM, pageWidthMM, 1.2, "F")
	doc.SetXY(pageMarginMM, 11)
	doc.SetFont(fontFamily, "B", 22)
	setColor(doc, colorWhite)
	doc.CellFormat(0, 10, title, "", 1, "L", false, 0, "")
	if sub != "" {
		doc.SetX(pageMarginMM)
		doc.SetFont(fontFamily, "", 11)
		setColor(doc, colorSubtle)
		doc.CellFormat(0, 7, sub, "", 1, "L", false, 0, "")
	}
	doc.SetY(bannerMM + 6)
	doc.SetX(pageMarginMM)
}

// task draws the heading of a task: its date on the left, its title on the right, and the margin that keeps the rest
// of the task in the right column.
func (p *painter) task(b block, title string) {
	doc := p.doc
	if b.tag == "" {
		doc.Ln(2)
		doc.SetFont(fontFamily, "B", 12)
		setColor(doc, colorInk)
		doc.MultiCell(0, 6, title, "", "L", false)
		doc.Ln(1)
		return
	}
	p.room(keepWithNextMM)
	doc.Ln(2)
	y := doc.GetY()
	p.taskTop, p.taskPage, p.inTask = y+0.5, doc.PageNo(), true
	if day, ok := parseDay(b.tag); ok && b.finished {
		doc.SetXY(pageMarginMM, y)
		doc.SetFont(fontFamily, "B", 11)
		setColor(doc, colorAccent)
		doc.CellFormat(dateColumnMM-4, 5.5, fmt.Sprintf("%02d %s", day.Day(), months[day.Month()-1]), "", 0, "L", false, 0, "")
		doc.SetXY(pageMarginMM, y+5.2)
		doc.SetFont(fontFamily, "", 8.5)
		setColor(doc, colorMuted)
		doc.CellFormat(dateColumnMM-4, 4.5, fmt.Sprintf("%d", day.Year()), "", 0, "L", false, 0, "")
	} else {
		doc.SetXY(pageMarginMM, y)
		doc.SetFont(fontFamily, "B", 8.5)
		setColor(doc, colorMuted)
		doc.CellFormat(dateColumnMM-4, 5.5, strings.ToUpper(p.translate(b.tag)), "", 0, "L", false, 0, "")
	}
	p.indent(pageMarginMM + dateColumnMM)
	doc.SetY(y)
	doc.SetFont(fontFamily, "B", 12)
	setColor(doc, colorInk)
	doc.MultiCell(0, 6, title, "", "L", false)
	doc.Ln(1.5)
}

// paragraph draws a text; a "Request:" or "Solution:" label is set in bold.
func (p *painter) paragraph(text string) {
	doc := p.doc
	for _, label := range []string{"Request:", "Solution:"} {
		if rest, ok := strings.CutPrefix(text, label+" "); ok {
			doc.SetFont(fontFamily, "B", 10)
			setColor(doc, colorMuted)
			doc.Write(lineHeightMM, label+" ")
			doc.SetFont(fontFamily, "", 10)
			setColor(doc, colorBody)
			doc.Write(lineHeightMM, rest)
			doc.Ln(lineHeightMM + 1.5)
			return
		}
	}
	doc.SetFont(fontFamily, "", 10)
	setColor(doc, colorBody)
	doc.MultiCell(0, lineHeightMM, text, "", "L", false)
	doc.Ln(2)
}

func parseDay(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	return day, err == nil
}
