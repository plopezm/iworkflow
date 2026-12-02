package components

import "github.com/a-h/templ"

// MarkdownBody is the answer of the preview endpoint: the Markdown as sanitized HTML. It is a plain component and not a
// generated template, so the request context that Render passes to it is the one the response is written with.
func MarkdownBody(rendered string) templ.Component { return templ.Raw(rendered) }
