package git

import "regexp"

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

// redactRemoteText returns text with the credentials of any remote URL in it removed: the userinfo of a URL, or the user and
// password of an scp-style remote, becomes ***@ and the value of a credential-like query parameter becomes ***. The rest of
// the text is kept as it is. Git output can carry the URL of a remote, so every text of a remote call goes through here before
// it is logged or returned.
//
// The query values go first. The userinfo rule runs to the last @ of a word, so on a URL whose query holds an @ it would
// hide the start of the value and leave its tail (token=ab@cd would show cd). Once the credential query values are gone, the
// remaining @ is the one that ends the userinfo.
func redactRemoteText(text string) string {
	text = tokenQuery.ReplaceAllString(text, "${1}"+redactedMark)
	text = urlUserinfo.ReplaceAllString(text, "${1}"+redactedMark+"@")
	return scpUserinfo.ReplaceAllString(text, "${1}"+redactedMark+"@")
}

// redactedError is an error whose text is already redacted. It still matches its cause with errors.Is and errors.As, so a
// caller that tests for a cancel keeps seeing it.
type redactedError struct {
	text  string
	cause error
}

func (e redactedError) Error() string { return e.text }

func (e redactedError) Unwrap() error { return e.cause }
