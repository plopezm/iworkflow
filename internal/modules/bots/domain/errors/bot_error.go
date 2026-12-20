// Package errors holds the business errors of the bots module.
package errors

import "errors"

// Sentinel errors. Callers test them with errors.Is.
var (
	// ErrInvalidBot means a field of the bot breaks an invariant.
	ErrInvalidBot = errors.New("invalid bot")
	// ErrBotNotFound means no bot has the requested id.
	ErrBotNotFound = errors.New("bot not found")
	// ErrInvalidProvider means a field of the model provider breaks an invariant.
	ErrInvalidProvider = errors.New("invalid provider")
	// ErrProviderNotFound means no provider has the requested id.
	ErrProviderNotFound = errors.New("provider not found")
	// ErrProviderInUse means a bot still uses the provider, so it cannot be deleted.
	ErrProviderInUse = errors.New("provider in use")
	// ErrRepository means the storage failed.
	ErrRepository = errors.New("bot storage failed")
)
