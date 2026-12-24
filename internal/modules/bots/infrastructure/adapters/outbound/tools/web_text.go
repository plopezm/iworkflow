package tools

import (
	"html"
	"net/url"
	"strings"
)

// htmlToText converts an HTML page to readable text. Scripts, styles and comments are dropped, block elements start a
// new line, and a link is written as its text followed by its absolute address in parentheses; relative addresses
// resolve against base. Entities are decoded and whitespace is collapsed. It is a single pass over the markup, not a
// parser, so it never builds a tree and never fails.
func htmlToText(src string, base string) string {
	baseURL, err := url.Parse(base)
	if err != nil {
		baseURL = nil
	}
	lower := lowerASCII(src)
	var out strings.Builder
	anchor := ""
	pos := 0
	for pos < len(src) {
		lt := strings.IndexByte(src[pos:], '<')
		if lt < 0 {
			out.WriteString(src[pos:])
			break
		}
		out.WriteString(src[pos : pos+lt])
		pos += lt
		if strings.HasPrefix(src[pos:], "<!--") {
			end := strings.Index(src[pos+4:], "-->")
			if end < 0 {
				break
			}
			pos += 4 + end + len("-->")
			continue
		}
		end := strings.IndexByte(src[pos:], '>')
		if end < 0 {
			break
		}
		tag := src[pos+1 : pos+end]
		pos += end + 1
		name, closing := tagName(tag)
		if !closing && isIgnoredTag(name) {
			closeAt := strings.Index(lower[pos:], "</"+name)
			if closeAt < 0 {
				break
			}
			pos += closeAt
			continue
		}
		switch {
		case name == "a" && closing:
			if anchor != "" {
				out.WriteString(" (" + anchor + ")")
				anchor = ""
			}
		case name == "a":
			anchor = resolveLink(baseURL, hrefOf(tag))
		case isBlockTag(name):
			out.WriteByte('\n')
		}
	}
	return normalizeText(html.UnescapeString(out.String()))
}

// isIgnoredTag reports whether the content of the element is markup or code, not text a reader sees.
func isIgnoredTag(name string) bool {
	return name == "script" || name == "style"
}

// isBlockTag reports whether the element starts a new line.
func isBlockTag(name string) bool {
	switch name {
	case "p", "div", "br", "hr", "li", "ul", "ol", "tr", "table", "section", "article", "header", "footer",
		"blockquote", "pre", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return false
}

// tagName returns the lower-case name of a tag and whether it is a closing tag. The tag text excludes the angle brackets.
func tagName(tag string) (string, bool) {
	tag = strings.TrimSpace(tag)
	closing := strings.HasPrefix(tag, "/")
	if closing {
		tag = tag[1:]
	}
	if end := strings.IndexAny(tag, " \t\r\n/"); end >= 0 {
		tag = tag[:end]
	}
	return lowerASCII(tag), closing
}

// hrefOf returns the raw href attribute of an opening tag, or an empty string when there is none.
func hrefOf(tag string) string {
	lower := lowerASCII(tag)
	i := strings.Index(lower, "href")
	if i < 1 || !isHTMLSpace(lower[i-1]) {
		return ""
	}
	rest := strings.TrimLeft(tag[i+len("href"):], " \t\r\n")
	if !strings.HasPrefix(rest, "=") {
		return ""
	}
	rest = strings.TrimLeft(rest[1:], " \t\r\n")
	if rest == "" {
		return ""
	}
	if quote := rest[0]; quote == '"' || quote == '\'' {
		end := strings.IndexByte(rest[1:], quote)
		if end < 0 {
			return ""
		}
		return rest[1 : 1+end]
	}
	if end := strings.IndexAny(rest, " \t\r\n"); end >= 0 {
		return rest[:end]
	}
	return rest
}

// resolveLink returns the absolute http or https address of raw, or an empty string when the link is not one a reader
// can follow: an empty or fragment-only reference, a relative one without a base, or any other scheme.
func resolveLink(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if base != nil {
		ref = base.ResolveReference(ref)
	}
	if ref.Scheme != "http" && ref.Scheme != "https" {
		return ""
	}
	return ref.String()
}

// normalizeText collapses the whitespace of each line, keeps at most one blank line between blocks and trims the ends.
func normalizeText(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if len(out) == 0 || blank {
				continue
			}
			blank = true
			out = append(out, "")
			continue
		}
		blank = false
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// lowerASCII lowers the ASCII letters of s and nothing else, so the result has the same length and the same indexes.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// isHTMLSpace reports whether c separates the parts of a tag.
func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}
