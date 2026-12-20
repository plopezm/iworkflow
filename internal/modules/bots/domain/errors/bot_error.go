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
	// ErrInvalidID means an id is not a safe name: only ASCII letters, digits, '-' and '_', at most 64 characters.
	// Ids become file names, so anything else is refused before a path is built.
	ErrInvalidID = errors.New("invalid id")
	// ErrInvalidMemory means a memory, its content or a memory query breaks an invariant.
	ErrInvalidMemory = errors.New("invalid memory")
	// ErrMemoryNotFound means the bot has no memory with the requested id.
	ErrMemoryNotFound = errors.New("memory not found")
	// ErrInvalidSession means a session, a message or its role or kind breaks an invariant.
	ErrInvalidSession = errors.New("invalid session")
	// ErrSessionNotFound means the bot has no session with the requested id.
	ErrSessionNotFound = errors.New("session not found")
	// ErrMemoryStorage means the bot's memory file could not be opened, read, written or removed.
	ErrMemoryStorage = errors.New("bot memory storage failed")
	// ErrEmbedding means the embeddings could not be computed; the memory is then kept lexical-only.
	ErrEmbedding = errors.New("embedding failed")
)
