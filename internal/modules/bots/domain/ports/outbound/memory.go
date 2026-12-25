package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/bots/domain/models"
)

// Clock gives the current time, so tests can fix it.
type Clock interface {
	Now() time.Time
}

// Embedder turns texts into vectors with one embeddings model. Every vector has the same dimension.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Embedders gives the embedder of an embeddings model. The adapter resolves the provider of the model.
type Embedders interface {
	For(ctx context.Context, model models.ModelRef) (Embedder, error)
}

// MemoryStores opens the per-bot memory files. A bot id that is not a safe file name is refused before any path is
// built.
type MemoryStores interface {
	// Open returns the store of the bot, creating its file if needed. The caller closes it.
	Open(ctx context.Context, botID string) (MemoryStore, error)
	// Delete removes the file of the bot and its SQLite side files. A missing file is not an error.
	Delete(ctx context.Context, botID string) error
}

// MemoryIndex is the memory of a bot: what it remembered, and the chunks searched to recall it.
type MemoryIndex interface {
	KnowledgeLog
	// CreateMemory stores a new memory with its chunks in one transaction.
	CreateMemory(ctx context.Context, memory models.Memory, chunks []models.Chunk) error
	// ReplaceMemory stores the new content of a memory and replaces its chunks. It fails with ErrMemoryNotFound.
	ReplaceMemory(ctx context.Context, memory models.Memory, chunks []models.Chunk) error
	// GetMemory fails with ErrMemoryNotFound.
	GetMemory(ctx context.Context, id string) (models.Memory, error)
	// GetStoredMemory returns the row as stored, without the domain checks. It fails with ErrMemoryNotFound.
	GetStoredMemory(ctx context.Context, id string) (StoredMemory, error)
	// ListMemories returns the memories, most recently changed first.
	ListMemories(ctx context.Context) ([]models.Memory, error)
	// DeleteMemory removes a memory and its chunks. It fails with ErrMemoryNotFound.
	DeleteMemory(ctx context.Context, id string) error
	// IndexedChunks returns the chunks that have a vector made with the given embeddings model.
	IndexedChunks(ctx context.Context, model string) ([]models.IndexedChunk, error)
	// CountStaleChunks returns how many chunks have no vector made with the given embeddings model.
	CountStaleChunks(ctx context.Context, model string) (int, error)
	// MatchChunks returns up to limit chunks whose text matches the query, best match first.
	MatchChunks(ctx context.Context, query string, limit int) ([]models.ChunkRef, error)
}

// SessionLog is the conversation history of a bot.
type SessionLog interface {
	// CreateSession stores a new session. Its id must not exist yet.
	CreateSession(ctx context.Context, session models.Session) error
	// GetSession fails with ErrSessionNotFound.
	GetSession(ctx context.Context, id string) (models.Session, error)
	// AppendMessage stores a message of an existing session.
	AppendMessage(ctx context.Context, message models.Message) error
	// ListMessages returns up to limit messages of the session, oldest first: the last ones recorded, of any role. A
	// session without messages, or an unknown one, gives none.
	ListMessages(ctx context.Context, sessionID string, limit int) ([]models.Message, error)
	// MatchMessages returns up to limit messages whose content matches the query, best match first.
	MatchMessages(ctx context.Context, query string, limit int) ([]models.MessageHit, error)
	// ListSessions returns up to limit sessions of the kind, the one written to last first. A session with no message comes
	// last. Each carries the text of its first user message.
	ListSessions(ctx context.Context, kind models.SessionKind, limit int) ([]models.SessionSummary, error)
}

// WebReadLog is what the sessions know of the web: whether one read web content (a web_search, web_fetch or http_request
// call ran in it), and which addresses it has seen. Once marked, a session stays marked for good, and a seen address stays
// seen: the bot and its tools never clear either.
type WebReadLog interface {
	// MarkWebRead marks the session. Marking a session twice is not an error.
	MarkWebRead(ctx context.Context, sessionID string) error
	// WebRead reports whether the session is marked.
	WebRead(ctx context.Context, sessionID string) (bool, error)
	// RecordSeenURLs records the canonical addresses the session has seen: those of a search result or of a user message.
	// Recording an address twice is not an error.
	RecordSeenURLs(ctx context.Context, sessionID string, urls []string) error
	// SeenURL reports whether the session has seen the canonical address, exactly.
	SeenURL(ctx context.Context, sessionID string, url string) (bool, error)
}

// MemoryStore is the open file of one bot: its memory, its sessions, its skills and its history of changes.
type MemoryStore interface {
	MemoryIndex
	SessionLog
	SkillStore
	ChangeLog
	LearningState
	WebReadLog
	// Transact runs work in one transaction on the file. Its changes commit together when work returns nil and are all
	// undone when it fails. The store passed to work is valid only inside work, and must not be closed. Transactions do
	// not nest.
	Transact(ctx context.Context, work func(tx MemoryChangeStore) error) error
	// Close releases the file.
	Close() error
}
