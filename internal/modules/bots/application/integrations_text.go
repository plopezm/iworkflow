package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// text returns s without any credential: the declared values and the usual forms of a credential. It scrubs a result or an error.
func (r redactor) text(s string) string {
	return tokenShapes.ReplaceAllString(r.declared(s), redactedText)
}

// ScrubResult returns text without the given credentials and without the usual forms of a credential, as the tool scrubs a
// result. An adapter that cuts a field before it returns the result calls it first, so a cut never leaves part of a credential.
func ScrubResult(secrets []string, text string) string {
	return newRedactor(secrets).text(text)
}

// declared returns s without the values the adapter declared as secret. Only the headline of a write is scrubbed this way: the
// arguments of a write are never scrubbed; a write that carries a declared secret is refused instead (see carriedBy).
func (r redactor) declared(s string) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, redactedText)
	}
	return s
}

// carriedBy reports whether the arguments of a write hold a declared secret in one of their decoded strings, keys or numbers,
// however the JSON spells them: a unicode escape or an escaped quote is the same text once decoded. It reads every token, so a
// repeated key hides none of its values. Arguments that are not JSON are refused by buildDetail before anything is asked.
func (r redactor) carriedBy(args json.RawMessage) bool {
	decoder := json.NewDecoder(bytes.NewReader(args))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		var text string
		switch v := token.(type) {
		case string:
			text = v
		case json.Number:
			text = v.String()
		default:
			continue
		}
		for _, secret := range r.secrets {
			if strings.Contains(text, secret) {
				return true
			}
		}
	}
}

// outcome is the result of an action that ran: its output, bounded and scrubbed, or its failure, scrubbed and bounded.
func (r redactor) outcome(output string, err error) (string, error) {
	if err != nil {
		return "", r.failure(err)
	}
	return cutBytes(r.text(output), maxIntegrationResultBytes, resultNote), nil
}

// failure is the error of an action that did not run to the end, or of a call an adapter refused before it ran. Either way it holds
// no credential and is bounded like a result. A refusal keeps its reason, so the user and the model learn what to fix; any other
// failure reads as a failed action.
func (r redactor) failure(err error) error {
	text := cutBytes(r.text(err.Error()), maxIntegrationResultBytes, resultNote)
	if errors.Is(err, berrors.ErrInvalidIntegrationArguments) {
		return integrationRefusal{text: text}
	}
	return fmt.Errorf("%w: %s", berrors.ErrIntegrationFailed, text)
}

// integrationRefusal is a call refused before it ran. Its text is the reason, and it is an ErrInvalidIntegrationArguments.
type integrationRefusal struct {
	text string
}

// Error returns the reason of the refusal.
func (e integrationRefusal) Error() string { return e.text }

// Is reports the refusal as an invalid argument, so callers test it with errors.Is like the other refusals.
func (e integrationRefusal) Is(target error) bool {
	return target == berrors.ErrInvalidIntegrationArguments
}

// cause is the cause of a failed check, scrubbed and bounded, for the error and the list the model reads. It is one line.
func (r redactor) cause(err error) string {
	return cutBytes(cleanText(r.text(err.Error())), maxCauseBytes, causeNote)
}

// buildSummary is the text the user reads before a write. It is the headline of the adapter, then every argument the write will
// send, by name, sorted, so the user sees the target and the content. Each cut says what it left out, and the full arguments are
// in the detail (see buildDetail). A write that carries a declared secret is refused before this runs, so the arguments are shown
// as they will be sent; only the headline has its declared secrets removed. Every hidden character is shown as an escape. It stays
// within the guard's limit.
func buildSummary(headline string, args json.RawMessage, scrubHeadline func(string) string) (string, error) {
	head := truncateRunes(cleanText(scrubHeadline(headline)), maxHeadlineRunes)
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
		parts = append(parts, cleanText(key)+": "+truncateRunes(cleanText(fieldText(values[key])), maxFieldRunes))
	}
	text := head
	if len(parts) > 0 {
		text += ". " + strings.Join(parts, "; ")
	}
	return cutBytes(text, guard.MaxSummaryBytes, summaryNote), nil
}

// buildDetail is the full text of the arguments of a write, as the user reads them before deciding: the arguments as they are sent, with each text as its decoded value (a
// line break shows as an escape) and every character a reader cannot see shown as an escape. Nothing is cut. A text above the guard's
// limit is refused instead, so the user never decides on part of the call.
func buildDetail(args json.RawMessage) (string, error) {
	if err := rejectRepeatedKeys(args); err != nil {
		return "", err
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, args, "", "  "); err != nil {
		return "", fmt.Errorf("%w: the arguments are not JSON", berrors.ErrInvalidIntegrationArguments)
	}
	readable, err := readableStrings(indented.Bytes())
	if err != nil {
		return "", fmt.Errorf("%w: the arguments are not JSON", berrors.ErrInvalidIntegrationArguments)
	}
	text := showHidden(readable, true)
	if len(text) > guard.MaxDetailBytes {
		return "", fmt.Errorf("%w: the arguments take %d bytes to show whole, and the limit is %d: send less text",
			berrors.ErrInvalidIntegrationArguments, len(text), guard.MaxDetailBytes)
	}
	return text, nil
}

// readableStrings returns a well-formed JSON text with each string literal replaced by its decoded text, quoted again without the
// HTML escapes. The layout and the order of the text stay as they are, so a unicode escape that spells a readable character reads
// as that character, and only the characters JSON requires to escape stay escaped.
func readableStrings(text []byte) (string, error) {
	var out strings.Builder
	for i := 0; i < len(text); {
		if text[i] != '"' {
			out.WriteByte(text[i])
			i++
			continue
		}
		end := i + 1
		for end < len(text) && text[end] != '"' {
			if text[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(text) {
			return "", errors.New("unterminated string")
		}
		var decoded string
		if err := json.Unmarshal(text[i:end+1], &decoded); err != nil {
			return "", fmt.Errorf("decode string: %w", err)
		}
		quoted, err := jsonString(decoded)
		if err != nil {
			return "", err
		}
		out.WriteString(quoted)
		i = end + 1
	}
	return out.String(), nil
}

// jsonString quotes text as a JSON string, without the HTML escapes the default encoder adds.
func jsonString(text string) (string, error) {
	var quoted bytes.Buffer
	encoder := json.NewEncoder(&quoted)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return "", fmt.Errorf("quote text: %w", err)
	}
	return strings.TrimSpace(quoted.String()), nil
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
// plane), and each byte that is not UTF-8 by \xXX. A line break stays when keepLineBreaks is set. The plain space is never escaped.
func showHidden(s string, keepLineBreaks bool) string {
	return showHiddenKeeping(s, keepLineBreaks, false)
}

// showHiddenKeeping is showHidden, and a tab stays too when keepTabs is set: the text of a diff is code, whose indentation must read
// as tabs. Other text, such as the arguments of a write that the user approves, keeps its tabs escaped.
func showHiddenKeeping(s string, keepLineBreaks bool, keepTabs bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
		case keepLineBreaks && r == '\n', keepTabs && r == '\t', !hidden(r):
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
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp, unicode.Zs) || invisibleMark(r)
}

// invisibleMark reports the characters that draw nothing although their category is a letter, a mark or a symbol: the variation
// selectors (also the Mongolian ones and the supplement), the Hangul fillers, the combining grapheme joiner, the Khmer vowels that
// are ignorable, and the braille blank. They are shown as escapes like the format characters.
func invisibleMark(r rune) bool {
	switch {
	case r >= 0xFE00 && r <= 0xFE0F, r >= 0xE0100 && r <= 0xE01EF:
		return true
	case r >= 0x180B && r <= 0x180D, r == 0x180F:
		return true
	case r == 0x115F, r == 0x1160, r == 0x3164, r == 0xFFA0:
		return true
	case r == 0x034F, r == 0x17B4, r == 0x17B5, r == 0x2800:
		return true
	}
	return false
}

// rejectRepeatedKeys refuses arguments that repeat a key of an object, at any depth. A write would show both values while only one of
// them is sent, so the user decides on text that does not match the call; the call is refused instead.
func rejectRepeatedKeys(args json.RawMessage) error {
	type frame struct {
		object    bool
		keys      map[string]bool
		expectKey bool
	}
	var stack []*frame
	decoder := json.NewDecoder(bytes.NewReader(args))
	valueDone := func() {
		if n := len(stack); n > 0 && stack[n-1].object {
			stack[n-1].expectKey = true
		}
	}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: the arguments are not JSON", berrors.ErrInvalidIntegrationArguments)
		}
		switch v := token.(type) {
		case json.Delim:
			switch v {
			case '{':
				stack = append(stack, &frame{object: true, keys: map[string]bool{}, expectKey: true})
			case '[':
				stack = append(stack, &frame{})
			default:
				stack = stack[:len(stack)-1]
				valueDone()
			}
		case string:
			if n := len(stack); n > 0 && stack[n-1].object && stack[n-1].expectKey {
				top := stack[n-1]
				if top.keys[v] {
					return fmt.Errorf("%w: the arguments repeat the key %q: send each key once", berrors.ErrInvalidIntegrationArguments, v)
				}
				top.keys[v] = true
				top.expectKey = false
				continue
			}
			valueDone()
		default:
			valueDone()
		}
	}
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
