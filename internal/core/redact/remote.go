// Package redact removes the credentials of a remote from the text that leaves a remote call: a log line or an error.
package redact

import (
	"regexp"
	"strings"
)

// redactedMark replaces the secret part of a remote URL in any text that leaves the refresh: a log line or an error.
const redactedMark = "***"

// urlUserinfo matches the userinfo of a URL that follows a scheme: everything up to the last @ of the word, so a password with
// an unescaped slash is hidden too. The cost is that a URL with an @ later in its path loses the part before that @; that
// is accepted, because a log line must never show a password. A word ends at a space only: a quote is legal in a password.
var urlUserinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)\S*@`)

// scpUserinfo matches the user and password of an scp-style remote (user:password@host:path, with no scheme). The user is
// required to be followed by a colon, so git@host:path (no password) is left as it is. The password may hold slashes; the
// first character after the colon is not a slash, so a scheme that was not redacted is not matched as a password.
var scpUserinfo = regexp.MustCompile(`(^|[\s'"(])[A-Za-z0-9._\-]+:[^\s'"/]\S*@`)

// tokenQuery matches a query parameter whose name looks like a credential (token, secret, password, key, auth, signature,
// credential, cookie, bearer, private or session) and its value. The name is case-insensitive; the value ends at the next
// separator or quote.
var tokenQuery = regexp.MustCompile(`(?i)([?&][^=&\s#'"]*(?:token|secret|pass|auth|key|sig|credential|cookie|bearer|private|session)[^=&\s#'"]*=)[^&\s#'"]*`)

// word is one run of text without a space: the redaction works on each word, so a URL is read from its own word only.
var word = regexp.MustCompile(`\S+`)

// hiddenTail is what a URL keeps after its hidden part: the quotes and separators that close it in the text.
const hiddenTail = `'":)`

// RemoteText returns text with the credentials of any remote URL in it removed: the userinfo of a URL, or the user and
// password of an scp-style remote, becomes ***@ and the value of a credential-like query parameter becomes ***. The rest of
// the text is kept as it is. Git output can carry the URL of a remote, so every text of a remote call goes through here before
// it is logged or returned.
func RemoteText(text string) string {
	return word.ReplaceAllStringFunc(text, redactWord)
}

// redactWord redacts one word of the text (see RemoteText).
//
// A credential-like query value holds an @ in one of two ways. When it follows the host of the URL (https://h/x?token=ab@cd),
// the @ is part of the value: the query goes first, so its whole value is hidden. When the password of the URL holds the
// query name (https://deploy:S3?key=x@h/r.git), the @ ends the userinfo, and the query value would hide only the tail of the
// password. A password is recognised by a colon in the authority that is not a port; for that URL the whole part after the
// scheme is hidden, since a value with an @ cannot be split into the password and the rest. A word where the @ comes first
// (https://deploy:p@ss@h/x?token=a@b) is the userinfo case, and the query goes first as before.
func redactWord(w string) string {
	if hidesPasswordQuery(w) {
		// The text before the scheme may hold an scp-style credential too, so the scp rule below still runs on it.
		w = hideAfterScheme(w)
	} else {
		w = tokenQuery.ReplaceAllString(w, "${1}"+redactedMark)
		w = urlUserinfo.ReplaceAllString(w, "${1}"+redactedMark+"@")
	}
	return scpUserinfo.ReplaceAllString(w, "${1}"+redactedMark+"@")
}

// hidesPasswordQuery reports whether the first credential query of the word sits in a password: a colon before it in the
// authority, no @ before it, and an @ after it.
func hidesPasswordQuery(w string) bool {
	loc := tokenQuery.FindStringIndex(w)
	scheme := strings.Index(w, "://")
	if loc == nil || scheme < 0 || loc[0] < scheme+len("://") {
		return false
	}
	authority := w[scheme+len("://") : loc[0]]
	return !strings.Contains(authority, "@") && isPassword(authority) && strings.Contains(w[loc[0]:], "@")
}

// isPassword reports whether the text between the scheme and a credential query holds a password. The colon of a password is
// one before the path, the query or the fragment: a colon in the path, or inside the brackets of an IPv6 host, is not one.
// After that colon, digits are a port when a path, a query or a fragment follows them; digits that end the text are a password,
// since a credential query starts right after the password.
func isPassword(authority string) bool {
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return false
		}
		authority = authority[end+1:]
	}
	head, terminated := authority, false
	if i := strings.IndexAny(authority, "/?#"); i >= 0 {
		head, terminated = authority[:i], true
	}
	_, after, found := strings.Cut(head, ":")
	return found && (!terminated || !isDigits(after))
}

// isDigits reports whether s is one or more ASCII digits.
func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// hideAfterScheme replaces everything after the scheme of the word with the mark, keeping the closing quotes and separators.
func hideAfterScheme(w string) string {
	cut := strings.Index(w, "://") + len("://")
	rest := w[cut:]
	trimmed := strings.TrimRight(rest, hiddenTail)
	return w[:cut] + redactedMark + rest[len(trimmed):]
}
