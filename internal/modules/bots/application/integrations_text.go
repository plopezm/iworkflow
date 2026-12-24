package application

import (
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

// Limits of the summary of a write: the headline and each argument are cut, and the whole stays within the guard's limit.
const (
	maxHeadlineRunes int    = 200
	maxFieldRunes    int    = 120
	redactedText     string = "[redacted]"
	ellipsis         string = "..."
	// noteReserve is the room the note of a cut takes, so the note stays within the limit.
	noteReserve int = 64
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

// outcome is the result of an action that ran: its output, bounded and scrubbed, or its failure, scrubbed.
func (r redactor) outcome(output string, err error) (string, error) {
	if err != nil {
		return "", r.failure(err)
	}
	return boundText(r.text(output), maxIntegrationResultBytes), nil
}

// failure is the error of an action that did not run to the end, with no credential in its message.
func (r redactor) failure(err error) error {
	return fmt.Errorf("%w: %s", berrors.ErrIntegrationFailed, r.text(err.Error()))
}

// buildSummary is the text the user reads before a write. It is the headline of the adapter, then every argument the write will
// send, by name, sorted, so the user sees the target and the content. Long values are cut. The text is scrubbed of credentials,
// stripped of control and bidirectional characters, and kept within the guard's limit. The arguments are the bytes the write
// will run with.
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
	return truncateBytes(text, guard.MaxSummaryBytes), nil
}

// fieldText is the text of one argument: a string as it is, any other value as its compact JSON.
func fieldText(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	return string(raw)
}

// cleanText makes text safe to show: control characters and bidirectional or invisible format characters are removed, line
// and paragraph separators and white space become single spaces.
func cleanText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			continue
		case unicode.IsSpace(r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r):
			b.WriteByte(' ')
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// truncateRunes cuts s to at most limit characters, marking the cut.
func truncateRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return string(runes[:limit]) + ellipsis
}

// truncateBytes cuts s to at most limit bytes on a character boundary, marking the cut within the limit.
func truncateBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

// boundText cuts text to at most limit bytes on a character boundary, and says how many bytes were left out. The note is part
// of the limit.
func boundText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit - noteReserve
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n[truncated: %d bytes left out]", len(text)-cut)
}
