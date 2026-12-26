package models

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxMemoryLength is the longest memory, in characters.
const maxMemoryLength = 20000

// Memory is one thing a bot chose to remember. Its content is split into chunks for search; the chunks are not part of
// the entity.
type Memory struct {
	id        string
	content   string
	createdAt time.Time
	updatedAt time.Time
}

// NewMemory validates a new memory and stamps it with now. The content is trimmed and must not be empty.
func NewMemory(id string, content string, now time.Time) (Memory, error) {
	if err := ValidateID(id); err != nil {
		return Memory{}, err
	}
	return newMemory(id, content, now, now)
}

// RestoreMemory rebuilds a stored memory, validating it again.
func RestoreMemory(id string, content string, createdAt time.Time, updatedAt time.Time) (Memory, error) {
	if err := ValidateID(id); err != nil {
		return Memory{}, err
	}
	return newMemory(id, content, createdAt, updatedAt)
}

func newMemory(id string, content string, createdAt time.Time, updatedAt time.Time) (Memory, error) {
	content = strings.TrimSpace(content)
	switch {
	case content == "":
		return Memory{}, invalidMemory("the content is required")
	case utf8.RuneCountInString(content) > maxMemoryLength:
		return Memory{}, invalidMemory("the content is too long")
	}
	return Memory{id: id, content: content, createdAt: createdAt, updatedAt: updatedAt}, nil
}

// Revise returns the memory with new content, keeping its id and creation time. The receiver is not changed.
func (m Memory) Revise(content string, now time.Time) (Memory, error) {
	return newMemory(m.id, content, m.createdAt, now)
}

// ID is the stable identifier of the memory within its bot.
func (m Memory) ID() string { return m.id }

// Content is the text the bot remembers.
func (m Memory) Content() string { return m.content }

// CreatedAt is when the memory was first saved.
func (m Memory) CreatedAt() time.Time { return m.createdAt }

// UpdatedAt is when the memory was last changed.
func (m Memory) UpdatedAt() time.Time { return m.updatedAt }

// Chunk is one piece of a memory as written to the store. Embedding is nil when the bot has no embeddings model, or
// when the embeddings failed and the chunk is kept for lexical search only. Model names the embeddings model.
type Chunk struct {
	Index     int
	Text      string
	Embedding []float32
	Model     string
}

// ChunkKey identifies a chunk within a bot's memory.
type ChunkKey struct {
	MemoryID string
	Index    int
}

// ChunkRef is a chunk found by search, with its text.
type ChunkRef struct {
	MemoryID string
	Index    int
	Text     string
}

// Key identifies the chunk.
func (c ChunkRef) Key() ChunkKey { return ChunkKey{MemoryID: c.MemoryID, Index: c.Index} }

// IndexedChunk is a stored chunk that has a vector, ready for similarity search.
type IndexedChunk struct {
	ChunkRef
	Model     string
	Embedding []float32
}

// MemoryHit is a chunk returned by memory search, with its fused score. Source is the knowledge source the chunk belongs to;
// the zero source means the chunk is a plain memory.
type MemoryHit struct {
	MemoryID string
	Index    int
	Text     string
	Score    float64
	Source   KnowledgeSource
	// File is the name of the file, under the folder, that holds the hit, when the source is a folder.
	File string
}

// ModelRef.Key identifies a model served by one provider; it tags the vectors computed with it.
func (m ModelRef) Key() string { return m.ProviderID + "\n" + m.Model }

func invalidMemory(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidMemory, reason)
}
