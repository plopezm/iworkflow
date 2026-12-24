package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// Limits of the text a write shows: the headline and each argument are cut, the whole stays within the guard's limit, and every
// cut says what it left out.
const (
	maxHeadlineRunes int    = 200
	maxFieldRunes    int    = 120
	redactedText     string = "[redacted]"
	// maxCauseBytes bounds the cause of a failed check that the error keeps, so the error cannot fill the model's context.
	maxCauseBytes int = 512
)

// tokenShapes matches the usual forms of a credential, so one is removed even when the adapter does not list it.
var tokenShapes = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]{8,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|ATATT[A-Za-z0-9_=-]{20,}`)

// redactor removes the credentials of one adapter from text. A value that is empty is not a secret; every other value is
// removed wherever it appears, longest first, so a secret that contains another one is removed whole.
type redactor struct {
	secrets []string
}

// newRedactor builds the redactor of the secrets an adapter declared.
func newRedactor(secrets []string) redactor {
	kept := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret != "" {
			kept = append(kept, secret)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	return redactor{secrets: kept}
}

// text returns s without any credential.
func (r redactor) text(s string) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, redactedText)
	}
	return tokenShapes.ReplaceAllString(s, redactedText)
}

// outcome is the result of an action that ran: its output, bounded and scrubbed, or its failure, scrubbed and bounded.
func (r redactor) outcome(output string, err error) (string, error) {
	if err != nil {
		return "", r.failure(err)
	}
	return cutBytes(r.text(output), maxIntegrationResultBytes, resultNote), nil
}

// failure is the error of an action that did not run to the end: no credential in it, and bounded like a result.
func (r redactor) failure(err error) error {
	return fmt.Errorf("%w: %s", berrors.ErrIntegrationFailed, cutBytes(r.text(err.Error()), maxIntegrationResultBytes, resultNote))
}

// cause is the cause of a failed check, scrubbed and bounded, for the error and the list the model reads. It is one line.
func (r redactor) cause(err error) string {
	return cutBytes(cleanText(r.text(err.Error())), maxCauseBytes, causeNote)
}

// buildSummary is the text the user reads before a write. It is the headline of the adapter, then every argument the write will
// send, by name, sorted, so the user sees the target and the content. Each cut says what it left out, and the full arguments are
// in the detail (see buildDetail). The text is scrubbed of credentials and shows every hidden character as an escape. It stays
// within the guard's limit.
func buildSummary(headline string, args json.RawMessage, scrub func(string) string) (string, error) {
	head := truncateRunes(cleanText(scrub(headline)), maxHeadlineRunes)
	if head == "" {
		return "", fmt.Errorf("%w: the action gave no summary", berrors.ErrInvalidIntegration)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(args, &values); err != nil {
		return "", fmt.Errorf("%w: the arguments are not an object", berrors.ErrInvalidIntegrationArguments)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, cleanText(scrub(key))+": "+truncateRunes(cleanText(scrub(fieldText(values[key]))), maxFieldRunes))
	}
	text := head
	if len(parts) > 0 {
		text += ". " + strings.Join(parts, "; ")
	}
	return cutBytes(text, guard.MaxSummaryBytes, summaryNote), nil
}

// buildDetail is the full text of the arguments of a write, as the user reads them before deciding: one argument per line, the
// credentials removed, and every character a reader cannot see shown as an escape. Nothing is cut. A text above the guard's
// limit is refused instead, so the user never decides on part of the call.
func buildDetail(args json.RawMessage, scrub func(string) string) (string, error) {
	var indented bytes.Buffer
	if err := json.Indent(&indented, args, "", "  "); err != nil {
		return "", fmt.Errorf("%w: the arguments are not JSON", berrors.ErrInvalidIntegrationArguments)
	}
	text := showHidden(scrub(indented.String()), true)
	if len(text) > guard.MaxDetailBytes {
		return "", fmt.Errorf("%w: the arguments take %d bytes to show whole, and the limit is %d: send less text",
			berrors.ErrInvalidIntegrationArguments, len(text), guard.MaxDetailBytes)
	}
	return text, nil
}

// fieldText is the text of one argument: a string as it is, any other value as its compact JSON.
func fieldText(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	return string(raw)
}

// cleanText makes text safe to show on one line: white space and the line and paragraph separators become single spaces, and
// each character a reader cannot see as itself is shown as an escape (see showHidden), never dropped.
func cleanText(s string) string {
	return showHidden(strings.Join(strings.Fields(s), " "), false)
}

// showHidden writes s with each character a reader cannot see as itself replaced by an escape: \uXXXX (\UXXXXXXXX above the basic
// plane), and each byte that is not UTF-8 by \xXX. A line break stays when keepLineBreaks is set. The plain space is never
// escaped.
func showHidden(s string, keepLineBreaks bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
		case keepLineBreaks && r == '\n', !hidden(r):
			b.WriteString(s[i : i+size])
		case r <= 0xFFFF:
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			fmt.Fprintf(&b, "\\U%08x", r)
		}
		i += size
	}
	return b.String()
}

// hidden reports whether r is a character a reader cannot see as itself: a control, a format (bidirectional or zero-width), a
// private-use or surrogate code point, a line or paragraph separator, or a space other than the plain one.
func hidden(r rune) bool {
	if r == ' ' {
		return false
	}
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp, unicode.Zs)
}

// truncateRunes cuts s to at most limit characters, and says how many were left out.
func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + fmt.Sprintf(" [cut: %d characters left out]", len(runes)-limit)
}

// cutBytes cuts s to at most limit bytes on a character boundary, and ends it with the note that says how many bytes were left
// out. The note is part of the limit: it is measured first, with the longest count the cut can leave.
func cutBytes(s string, limit int, note func(removed int) string) string {
	if len(s) <= limit {
		return s
	}
	cut := limit - len(note(len(s)))
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + note(len(s)-cut)
}

// summaryNote says what the summary of a write left out.
func summaryNote(removed int) string {
	return fmt.Sprintf(" [summary cut: %d bytes left out]", removed)
}

// resultNote says what a result or a failure left out.
func resultNote(removed int) string {
	return fmt.Sprintf("\n[truncated: %d bytes left out]", removed)
}

// causeNote says what the cause of a failed check left out. It is one line, like the cause.
func causeNote(removed int) string {
	return fmt.Sprintf(" [truncated: %d bytes left out]", removed)
}

// listNote says what the list of the integrations left out, and how to see one integration at a time.
func listNote(removed int) string {
	return fmt.Sprintf("\n[truncated: %d bytes left out; list one integration at a time with integration=<id>]", removed)
}
