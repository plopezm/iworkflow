// Package markdown renders Markdown agent messages to HTML safely.
//
// Raw HTML is shown as escaped text, never injected into the DOM. Links and images with schemes
// other than http, https, mailto, fragments and root-relative paths are replaced by "#". Bare URLs become links and
// open in a new tab. Paths of the disk (Unix, Windows, UNC, with an optional :line) become anchors with a
// data-file-path attribute that the page script opens; they never carry a destination of their own.
package markdown

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// placeholderURL replaces every link or image destination that is not safe.
const placeholderURL string = "#"

// isSafeURL reports whether url may be used as a link or image destination.
func isSafeURL(url string) bool {
	lower := strings.ToLower(strings.TrimSpace(url))
	for _, scheme := range [...]string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return strings.HasPrefix(lower, "#") ||
		(strings.HasPrefix(lower, "/") && !strings.HasPrefix(lower, "//") && !strings.HasPrefix(lower, "/\\"))
}

// isExternalURL reports whether url leaves the application, so it opens in a new tab.
func isExternalURL(url string) bool {
	lower := strings.ToLower(strings.TrimSpace(url))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// sanitizer neutralizes unsafe link and image destinations before rendering.
type sanitizer struct{}

// Transform implements parser.ASTTransformer.
func (sanitizer) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	// The walk callback never returns an error, so the result of ast.Walk is always nil.
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch typed := node.(type) {
		case *ast.Link:
			if !isSafeURL(string(typed.Destination)) {
				typed.Destination = []byte(placeholderURL)
			} else if isExternalURL(string(typed.Destination)) {
				typed.SetAttribute([]byte("target"), []byte("_blank"))
				typed.SetAttribute([]byte("rel"), []byte("noopener noreferrer"))
			}
		case *ast.Image:
			if !isSafeURL(string(typed.Destination)) {
				typed.Destination = []byte(placeholderURL)
			}
		}
		return ast.WalkContinue, nil
	})
}

// textRenderer replaces the default raw HTML and autolink rendering with the safe variants.
type textRenderer struct{}

// RegisterFuncs implements renderer.NodeRenderer.
func (textRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHTMLBlock, renderHTMLBlockAsText)
	reg.Register(ast.KindRawHTML, renderRawHTMLAsText)
	reg.Register(ast.KindAutoLink, renderSafeAutoLink)
}

// renderHTMLBlockAsText writes the lines of an HTML block escaped, with no paragraph wrapper.
func renderHTMLBlockAsText(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	block := node.(*ast.HTMLBlock)
	if entering {
		for index := range block.Lines().Len() {
			if err := writeEscaped(w, segmentValue(block.Lines().At(index), source)); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	}
	if block.HasClosure() {
		closure := block.ClosureLine
		if err := writeEscaped(w, closure.Value(source)); err != nil {
			return ast.WalkStop, err
		}
	}
	return ast.WalkContinue, nil
}

// renderRawHTMLAsText writes inline raw HTML escaped as text.
func renderRawHTMLAsText(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := node.(*ast.RawHTML)
	for index := range raw.Segments.Len() {
		if err := writeEscaped(w, segmentValue(raw.Segments.At(index), source)); err != nil {
			return ast.WalkStop, err
		}
	}
	return ast.WalkSkipChildren, nil
}

// renderSafeAutoLink writes an autolink whose href is neutralized when the scheme is not allowed.
func renderSafeAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	link := node.(*ast.AutoLink)
	href := string(util.URLEscape(link.URL(source), false))
	if link.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
		href = "mailto:" + href
	}
	if strings.HasPrefix(strings.ToLower(href), "www.") {
		href = "http://" + href
	}
	if !isSafeURL(href) {
		href = placeholderURL
	}
	opening := `<a href="`
	closing := `">`
	if isExternalURL(href) {
		closing = `" target="_blank" rel="noopener noreferrer">`
	}
	if _, err := w.WriteString(opening); err != nil {
		return ast.WalkStop, fmt.Errorf("write autolink: %w", err)
	}
	if err := writeEscaped(w, []byte(href)); err != nil {
		return ast.WalkStop, err
	}
	if _, err := w.WriteString(closing); err != nil {
		return ast.WalkStop, fmt.Errorf("write autolink: %w", err)
	}
	if err := writeEscaped(w, link.Label(source)); err != nil {
		return ast.WalkStop, err
	}
	if _, err := w.WriteString(`</a>`); err != nil {
		return ast.WalkStop, fmt.Errorf("write autolink: %w", err)
	}
	return ast.WalkSkipChildren, nil
}

// segmentValue returns the bytes of segment within source.
func segmentValue(segment text.Segment, source []byte) []byte {
	return segment.Value(source)
}

// writeEscaped writes raw with HTML escaping.
func writeEscaped(w util.BufWriter, raw []byte) error {
	if _, err := w.Write(util.EscapeHTML(raw)); err != nil {
		return fmt.Errorf("write escaped html: %w", err)
	}
	return nil
}

// imageLinkRenderer writes an image as a link to its destination, with its alternative text as the link's text. An image with
// no alternative text shows its destination. The page never requests the image: the reader follows the link or does not.
type imageLinkRenderer struct{}

// RegisterFuncs implements renderer.NodeRenderer.
func (imageLinkRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, renderImageAsLink)
}

// renderImageAsLink opens the link when the image starts and closes it when the image ends. The alternative text is written by
// the children, as the text of the link.
func renderImageAsLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	image := node.(*ast.Image)
	if insideLink(image) {
		// A link cannot hold another: the image is only its text, and the outer link keeps its destination.
		if entering && !image.HasChildren() {
			if err := writeEscaped(w, image.Destination); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	}
	if !entering {
		if _, err := w.WriteString("</a>"); err != nil {
			return ast.WalkStop, fmt.Errorf("write image link: %w", err)
		}
		return ast.WalkContinue, nil
	}
	if _, err := w.WriteString(`<a href="`); err != nil {
		return ast.WalkStop, fmt.Errorf("write image link: %w", err)
	}
	if err := writeEscaped(w, util.URLEscape(image.Destination, true)); err != nil {
		return ast.WalkStop, err
	}
	closing := `">`
	if isExternalURL(string(image.Destination)) {
		closing = `" target="_blank" rel="noopener noreferrer">`
	}
	if _, err := w.WriteString(closing); err != nil {
		return ast.WalkStop, fmt.Errorf("write image link: %w", err)
	}
	if !image.HasChildren() {
		if err := writeEscaped(w, image.Destination); err != nil {
			return ast.WalkStop, err
		}
	}
	return ast.WalkContinue, nil
}

func insideLink(node ast.Node) bool {
	for parent := node.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Kind() == ast.KindLink {
			return true
		}
	}
	return false
}

// Render converts Markdown to HTML without raw HTML or dangerous links.
func Render(source string) (string, error) {
	return renderMarkdown(source, false)
}

// renderMarkdown converts Markdown to HTML. With imagesAsLinks every image is a link instead of an image element.
func renderMarkdown(source string, imagesAsLinks bool) (string, error) {
	// In goldmark a lower priority value overrides the built-in renderers (priority 1000).
	nodeRenderers := []util.PrioritizedValue{util.Prioritized(textRenderer{}, 100), util.Prioritized(fileLinkRenderer{}, 100)}
	if imagesAsLinks {
		nodeRenderers = append(nodeRenderers, util.Prioritized(imageLinkRenderer{}, 100))
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList, extension.Linkify),
		goldmark.WithParserOptions(
			parser.WithASTTransformers(util.Prioritized(sanitizer{}, 100), util.Prioritized(pathLinker{}, 200)),
		),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(nodeRenderers...)),
	)
	var out bytes.Buffer
	if err := md.Convert([]byte(source), &out); err != nil {
		return "", fmt.Errorf("render markdown: %w", err)
	}
	return out.String(), nil
}

// IsPath reports whether path names a Markdown file, by its extension (pure).
func IsPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".markdown")
}

// HTML renders text as sanitized HTML. Text that cannot be rendered is returned as escaped text.
func HTML(text string) string {
	rendered, err := Render(text)
	if err != nil {
		return html.EscapeString(text)
	}
	return rendered
}

// HTMLNoImages renders text as HTML for a reader that must not load anything by itself, such as a bot's answer: every image
// is a link to its destination, so no remote resource is requested when the page is shown. Unsafe destinations are neutralized
// as in HTML. Text that cannot be rendered is returned as escaped text.
func HTMLNoImages(text string) string {
	rendered, err := renderMarkdown(text, true)
	if err != nil {
		return html.EscapeString(text)
	}
	return rendered
}
