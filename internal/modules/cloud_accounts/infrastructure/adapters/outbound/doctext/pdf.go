package doctext

import (
	"bytes"
	"context"
	"fmt"

	"github.com/ledongthuc/pdf"
)

// operatorCheckEvery is how many content operators pass between two checks of the context.
const operatorCheckEvery = 1024

// readPDF writes the text of every page of a PDF to out, in content order. It walks the content streams with the
// library's Interpret and applies the same text operators as its GetPlainText, but it can stop while parsing: the
// library builds a page's whole text before returning it, so its output could not be capped.
func readPDF(ctx context.Context, data []byte, out *sink) error {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return notText("the PDF cannot be opened")
	}
	pages := reader.NumPage()
	if pages > maxPDFPages {
		return notText("the PDF has too many pages")
	}
	budget := &operatorBudget{ctx: ctx, left: maxPDFOperators}
	for num := 1; num <= pages; num++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("request stopped: %w", err)
		}
		page := reader.Page(num)
		if page.V.IsNull() {
			continue
		}
		readPage(page, out, budget)
	}
	return nil
}

// readPage writes the text shown by the content stream of one page. Its operators are counted against budget.
func readPage(page pdf.Page, out *sink, budget *operatorBudget) {
	contents := page.V.Key("Contents")
	if contents.Kind() == pdf.Null {
		return
	}
	encodings := map[string]pdf.TextEncoding{}
	var enc pdf.TextEncoding = rawEncoding{}
	emit := func(text string) {
		if err := out.add(text); err != nil {
			panic(stop{err: err})
		}
	}
	show := func(v pdf.Value) {
		switch v.Kind() {
		case pdf.String:
			emit(enc.Decode(v.RawString()))
		case pdf.Array:
			for i := 0; i < v.Len(); i++ {
				if x := v.Index(i); x.Kind() == pdf.String {
					emit(enc.Decode(x.RawString()))
				}
			}
		}
	}
	pdf.Interpret(contents, func(stk *pdf.Stack, op string) {
		budget.spend()
		args := popArgs(stk)
		switch op {
		case "BT", "T*":
			emit("\n")
		case "Tf":
			if len(args) == 2 {
				enc = fontEncoding(page, encodings, args[0].Name())
			}
		case "'":
			if len(args) == 1 {
				emit("\n")
				show(args[0])
			}
		case "\"":
			if len(args) == 3 {
				emit("\n")
				show(args[2])
			}
		case "Tj":
			if len(args) == 1 {
				show(args[0])
			}
		case "TJ":
			if len(args) == 1 {
				show(args[0])
			}
		}
	})
}

// fontEncoding returns the text encoding of a font of the page, built once per page. A name the page does not define
// shows its bytes as they are, as the library does.
func fontEncoding(page pdf.Page, encodings map[string]pdf.TextEncoding, name string) pdf.TextEncoding {
	if enc, ok := encodings[name]; ok {
		return enc
	}
	font := page.Font(name)
	var enc pdf.TextEncoding = rawEncoding{}
	if !font.V.IsNull() {
		enc = font.Encoder()
	}
	encodings[name] = enc
	return enc
}

// rawEncoding shows the bytes of a string as they are.
type rawEncoding struct{}

func (rawEncoding) Decode(raw string) string { return raw }

// popArgs pops every value on the stack and returns them with the bottom of the stack first.
func popArgs(stk *pdf.Stack) []pdf.Value {
	n := stk.Len()
	args := make([]pdf.Value, n)
	for i := n - 1; i >= 0; i-- {
		args[i] = stk.Pop()
	}
	return args
}

// operatorBudget counts the content operators of a document. It stops the parse when the count is spent, and when
// the context is done, by panicking with a stop that guarded turns into the error.
type operatorBudget struct {
	ctx  context.Context
	left int
}

func (b *operatorBudget) spend() {
	b.left--
	if b.left < 0 {
		panic(stop{err: notText("the PDF has too many content operators")})
	}
	if b.left%operatorCheckEvery == 0 {
		if err := b.ctx.Err(); err != nil {
			panic(stop{err: fmt.Errorf("request stopped: %w", err)})
		}
	}
}
