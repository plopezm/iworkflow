// Package errors holds the business errors of the cloud accounts feature.
package errors

import "errors"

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
	// ErrProvider is any other failure reported by the provider.
	ErrProvider = errors.New("the provider failed")
)
