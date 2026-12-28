// Package errors holds the business errors of the cloud accounts feature.
package errors

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidMail is an outgoing message that cannot be sent as written.
	ErrInvalidMail = errors.New("invalid mail")
	// ErrInvalidFile is a new file that cannot be uploaded as written.
	ErrInvalidFile = errors.New("invalid file")
	// ErrUnauthorized means the provider refused the credential: the user has to connect the account again.
	ErrUnauthorized = errors.New("the account is not authorized, connect it again")
	// ErrNotFound means the message or file does not exist for this account.
	ErrNotFound = errors.New("not found")
	// ErrNotText is a file whose content has no text form.
	ErrNotText = errors.New("the file is not text")
	// ErrTooLarge is a content larger than models.MaxTextBytes.
	ErrTooLarge = errors.New("the content is too large")
	// ErrReaderUnavailable means the document reader could not run on this host. It is a failure of the server, not of the file, so the
	// same document can be read again later. It is never ErrNotText.
	ErrReaderUnavailable = errors.New("the document reader is unavailable, try again later")
	// ErrProvider is any other failure reported by the provider.
	ErrProvider = errors.New("the provider failed")
	// ErrSendOutcomeUnknown means a send may have reached the provider although no definite answer came back: the request
	// was written and the reply is missing, unreadable, late or a gateway failure. It wraps ErrProvider. The message may
	// already be sent, so it must not be sent again before the sent folder is checked. Its text never carries a body,
	// a header or a secret.
	ErrSendOutcomeUnknown = fmt.Errorf("%w: the message may have been sent, do not retry before checking the sent folder", ErrProvider)
)
