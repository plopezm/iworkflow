package git

// redactedError is an error whose text is already redacted (see redact.RemoteText). It still matches its cause with
// errors.Is and errors.As, so a caller that tests for a cancel keeps seeing it.
type redactedError struct {
	text  string
	cause error
}

func (e redactedError) Error() string { return e.text }

func (e redactedError) Unwrap() error { return e.cause }
