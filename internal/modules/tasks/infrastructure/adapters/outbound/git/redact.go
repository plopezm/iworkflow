package git

import "regexp"

// redactedMark replaces the secret part of a remote URL in any text that leaves the refresh: a log line or an error.
const redactedMark = "***"

// urlUserinfo matches the userinfo of a URL (user, or user:token, before the @) that follows a scheme. It cannot cross a
// slash or a space, so it stops at the host; the last @ before the host is the one that closes the userinfo.
var urlUserinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)[^\s/]*@`)

// tokenQuery matches a query parameter whose name looks like a credential (token, secret, password, key, auth, signature or
// credential) and its value. The name is case-insensitive; the value ends at the next separator or quote.
var tokenQuery = regexp.MustCompile(`(?i)([?&][^=&\s#'"]*(?:token|secret|pass|auth|key|sig|credential)[^=&\s#'"]*=)[^&\s#'"]*`)

// redactRemoteText returns text with the credentials of any URL in it removed: the userinfo becomes ***@ and the value of a
// token-like query parameter becomes ***. The rest of the text is kept as it is. Git output can carry the URL of a remote,
// so every text of a remote call goes through here before it is logged or returned.
func redactRemoteText(text string) string {
	text = urlUserinfo.ReplaceAllString(text, "${1}"+redactedMark+"@")
	return tokenQuery.ReplaceAllString(text, "${1}"+redactedMark)
}

// redactedError is an error whose text is already redacted. It still matches its cause with errors.Is and errors.As, so a
// caller that tests for a cancel keeps seeing it.
type redactedError struct {
	text  string
	cause error
}

func (e redactedError) Error() string { return e.text }

func (e redactedError) Unwrap() error { return e.cause }
