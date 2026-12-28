package google

import (
	"html"
	"regexp"
	"strings"
)

// Patterns for htmlToText. Scripts, styles, heads and comments go entirely; block boundaries become line breaks;
// the remaining tags are dropped; then entities are decoded so that "&lt;b&gt;" stays visible text.
var (
	reHidden     = regexp.MustCompile(`(?is)<!--.*?-->|<(?:script|style|head)\b[^>]*>.*?</(?:script|style|head)\s*>`)
	reBreak      = regexp.MustCompile(`(?i)<br\s*/?>|</(?:p|div|li|tr|h[1-6])\s*>`)
	reTag        = regexp.MustCompile(`(?s)<[^>]*>`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
)

// htmlToText reduces an HTML body to plain text. It is a best-effort reduction for reading, not a sanitizer: the
// result is never rendered, only returned as text.
func htmlToText(markup string) string {
	text := reHidden.ReplaceAllString(markup, "")
	text = reBreak.ReplaceAllString(text, "\n")
	text = reTag.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = reBlankLines.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}
