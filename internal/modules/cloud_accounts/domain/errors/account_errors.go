package errors

import "errors"

var (
	// ErrInvalidAccount is an account, setting or secret that cannot be stored as written. Wrap it with the reason.
	ErrInvalidAccount = errors.New("invalid account")
	// ErrAliasTaken means another account already has the alias.
	ErrAliasTaken = errors.New("an account with this alias already exists")
	// ErrAccountNotFound means no account has the id.
	ErrAccountNotFound = errors.New("account not found")
	// ErrBotNotFound means a bot to assign does not exist.
	ErrBotNotFound = errors.New("bot not found")
	// ErrWrongAuth means the operation does not apply to the auth mode of the account (for example a password on an
	// OAuth account).
	ErrWrongAuth = errors.New("the operation does not apply to this kind of account")
	// ErrNotConnected means the account has no credential in the vault: the user has to connect it.
	ErrNotConnected = errors.New("the account is not connected")
	// ErrKeyringUnavailable means the OS keyring is missing, locked or did not answer in time. Secrets are never kept
	// anywhere else, so the operation fails.
	ErrKeyringUnavailable = errors.New("the system keyring is unavailable or locked: unlock it and try again")
	// ErrSecretNotFound means the vault has no entry of that kind for the account.
	ErrSecretNotFound = errors.New("secret not found")
	// ErrOAuthTimeout means the browser sign-in was not completed in time.
	ErrOAuthTimeout = errors.New("the sign-in timed out, start it again")
	// ErrOAuthRejected means the sign-in was denied, did not complete or the provider refused the exchange.
	ErrOAuthRejected = errors.New("the sign-in was not completed, start it again")
	// ErrRepository is a failure of the account store that is not a business error.
	ErrRepository = errors.New("the account store failed")
	// ErrRedirectRefused means a provider answered with a redirect, which the authorized client never follows.
	ErrRedirectRefused = errors.New("redirects are not followed for provider requests")
)
