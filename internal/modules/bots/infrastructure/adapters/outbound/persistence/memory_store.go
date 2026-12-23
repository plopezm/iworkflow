package persistence

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memoryfts"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memorygen"
)

// timeLayout is fixed-width UTC, so the stored timestamps sort as text.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

// memoryStore is the open file of one bot. It implements outbound.MemoryStore on sqlc queries. A store handed to a
// transaction (see Transact) has inside set: its queries are bound to that transaction, and it never begins another.
type memoryStore struct {
	handle  *sql.DB
	queries *memorygen.Queries
	search  *memoryfts.Queries
	inside  bool
}

var _ outbound.MemoryStore = (*memoryStore)(nil)

func newMemoryStore(handle *sql.DB) *memoryStore {
	return &memoryStore{handle: handle, queries: memorygen.New(handle), search: memoryfts.New(handle)}
}

// Close releases the file.
func (s *memoryStore) Close() error {
	if err := s.handle.Close(); err != nil {
		return storageError(err)
	}
	return nil
}

// CreateMemory stores a memory and its chunks in one transaction.
func (s *memoryStore) CreateMemory(ctx context.Context, memory models.Memory, chunks []models.Chunk) error {
	return s.inTx(ctx, func(q *memorygen.Queries) error {
		err := q.InsertMemory(ctx, memorygen.InsertMemoryParams{
			ID: memory.ID(), Content: memory.Content(), CreatedAt: formatTime(memory.CreatedAt()), UpdatedAt: formatTime(memory.UpdatedAt()),
		})
		if err != nil {
			return storageError(err)
		}
		return insertChunks(ctx, q, memory.ID(), chunks)
	})
}

// ReplaceMemory stores the new content of a memory and replaces its chunks in one transaction.
func (s *memoryStore) ReplaceMemory(ctx context.Context, memory models.Memory, chunks []models.Chunk) error {
	return s.inTx(ctx, func(q *memorygen.Queries) error {
		changed, err := q.UpdateMemory(ctx, memorygen.UpdateMemoryParams{
			Content: memory.Content(), UpdatedAt: formatTime(memory.UpdatedAt()), ID: memory.ID(),
		})
		if err != nil {
			return storageError(err)
		}
		if changed == 0 {
			return berrors.ErrMemoryNotFound
		}
		if err := q.DeleteChunksOfMemory(ctx, memory.ID()); err != nil {
			return storageError(err)
		}
		return insertChunks(ctx, q, memory.ID(), chunks)
	})
}

// GetMemory fails with ErrMemoryNotFound.
func (s *memoryStore) GetMemory(ctx context.Context, id string) (models.Memory, error) {
	row, err := s.queries.GetMemory(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Memory{}, berrors.ErrMemoryNotFound
	}
	if err != nil {
		return models.Memory{}, storageError(err)
	}
	return toMemory(row)
}

// ListMemories returns the memories, most recently changed first.
func (s *memoryStore) ListMemories(ctx context.Context) ([]models.Memory, error) {
	rows, err := s.queries.ListMemories(ctx)
	if err != nil {
		return nil, storageError(err)
	}
	memories := make([]models.Memory, 0, len(rows))
	for _, row := range rows {
		memory, err := toMemory(row)
		if err != nil {
			return nil, err
		}
		memories = append(memories, memory)
	}
	return memories, nil
}

// DeleteMemory removes a memory; its chunks go with it. It fails with ErrMemoryNotFound.
func (s *memoryStore) DeleteMemory(ctx context.Context, id string) error {
	changed, err := s.queries.DeleteMemory(ctx, id)
	if err != nil {
		return storageError(err)
	}
	if changed == 0 {
		return berrors.ErrMemoryNotFound
	}
	return nil
}

// IndexedChunks returns the chunks that have a vector made with the given model.
func (s *memoryStore) IndexedChunks(ctx context.Context, model string) ([]models.IndexedChunk, error) {
	rows, err := s.queries.ListChunkVectorsOfModel(ctx, model)
	if err != nil {
		return nil, storageError(err)
	}
	chunks := make([]models.IndexedChunk, 0, len(rows))
	for _, row := range rows {
		vector, err := decodeVector(row.Embedding)
		if err != nil {
			return nil, storageError(fmt.Errorf("chunk %d of memory %s: %w", row.Idx, row.MemoryID, err))
		}
		chunks = append(chunks, models.IndexedChunk{
			ChunkRef:  models.ChunkRef{MemoryID: row.MemoryID, Index: int(row.Idx), Text: row.Text},
			Model:     row.Model,
			Embedding: vector,
		})
	}
	return chunks, nil
}

// CountStaleChunks counts the chunks without a vector made with the given model.
func (s *memoryStore) CountStaleChunks(ctx context.Context, model string) (int, error) {
	count, err := s.queries.CountChunksWithoutVectorOfModel(ctx, model)
	if err != nil {
		return 0, storageError(err)
	}
	return int(count), nil
}

// MatchChunks returns up to limit chunks matching the words of the query, best match first (FTS5 BM25).
func (s *memoryStore) MatchChunks(ctx context.Context, query string, limit int) ([]models.ChunkRef, error) {
	expression := ftsExpression(query)
	if expression == "" || limit <= 0 {
		return nil, nil
	}
	rows, err := s.search.MatchChunks(ctx, memoryfts.MatchChunksParams{Query: validText(expression), MaxRows: int64(limit)})
	if err != nil {
		return nil, storageError(err)
	}
	refs := make([]models.ChunkRef, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, models.ChunkRef{MemoryID: row.MemoryID, Index: int(row.Idx), Text: row.Text})
	}
	return refs, nil
}

// CreateSession stores a new session.
func (s *memoryStore) CreateSession(ctx context.Context, session models.Session) error {
	err := s.queries.InsertSession(ctx, memorygen.InsertSessionParams{
		ID: session.ID(), Kind: string(session.Kind()), CreatedAt: formatTime(session.CreatedAt()),
	})
	if err != nil {
		return storageError(err)
	}
	return nil
}

// GetSession fails with ErrSessionNotFound.
func (s *memoryStore) GetSession(ctx context.Context, id string) (models.Session, error) {
	row, err := s.queries.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Session{}, berrors.ErrSessionNotFound
	}
	if err != nil {
		return models.Session{}, storageError(err)
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return models.Session{}, storageError(fmt.Errorf("stored session %s: %w", row.ID, err))
	}
	session, err := models.RestoreSession(row.ID, models.SessionKind(row.Kind), createdAt)
	if err != nil {
		return models.Session{}, fmt.Errorf("%w: stored session %s: %w", berrors.ErrMemoryStorage, row.ID, err)
	}
	return session, nil
}

// AppendMessage stores a message of a session.
func (s *memoryStore) AppendMessage(ctx context.Context, message models.Message) error {
	err := s.queries.InsertMessage(ctx, memorygen.InsertMessageParams{
		SessionID: message.SessionID(), Kind: string(message.Kind()), Role: string(message.Role()),
		Content: message.Content(), CreatedAt: formatTime(message.CreatedAt()),
	})
	if err != nil {
		return storageError(err)
	}
	return nil
}

// ListMessages returns up to limit messages of the session, oldest first: the newest rows are read first, then reversed.
func (s *memoryStore) ListMessages(ctx context.Context, sessionID string, limit int) ([]models.Message, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.queries.ListMessagesOfSession(ctx, memorygen.ListMessagesOfSessionParams{SessionID: sessionID, MaxRows: int64(limit)})
	if err != nil {
		return nil, storageError(err)
	}
	messages := make([]models.Message, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		createdAt, err := parseTime(row.CreatedAt)
		if err != nil {
			return nil, storageError(fmt.Errorf("stored message %d of session %s: %w", row.ID, row.SessionID, err))
		}
		message, err := models.RestoreMessage(row.SessionID, models.SessionKind(row.Kind), models.Role(row.Role), row.Content, createdAt)
		if err != nil {
			return nil, fmt.Errorf("%w: stored message %d of session %s: %w", berrors.ErrMemoryStorage, row.ID, row.SessionID, err)
		}
		messages = append(messages, message)
	}
	return messages, nil
}

// MatchMessages returns up to limit messages matching the words of the query, best match first (FTS5 BM25).
func (s *memoryStore) MatchMessages(ctx context.Context, query string, limit int) ([]models.MessageHit, error) {
	expression := ftsExpression(query)
	if expression == "" || limit <= 0 {
		return nil, nil
	}
	rows, err := s.search.MatchMessages(ctx, memoryfts.MatchMessagesParams{Query: validText(expression), MaxRows: int64(limit)})
	if err != nil {
		return nil, storageError(err)
	}
	hits := make([]models.MessageHit, 0, len(rows))
	for _, row := range rows {
		createdAt, err := parseTime(row.CreatedAt)
		if err != nil {
			return nil, storageError(fmt.Errorf("stored message of session %s: %w", row.SessionID, err))
		}
		hits = append(hits, models.MessageHit{
			SessionID: row.SessionID, Kind: models.SessionKind(row.Kind), Role: models.Role(row.Role),
			Content: row.Content, CreatedAt: createdAt,
		})
	}
	return hits, nil
}

// Transact runs work in one transaction on the file. Every write made through the store handed to work is part of it:
// they all commit when work returns nil, and all roll back when it fails. Transactions do not nest.
func (s *memoryStore) Transact(ctx context.Context, work func(tx outbound.MemoryChangeStore) error) error {
	if s.inside {
		return fmt.Errorf("%w: transactions do not nest", berrors.ErrMemoryStorage)
	}
	return s.immediate(ctx, func(scoped *memoryStore) error { return work(scoped) })
}

// inTx runs work on the queries of one transaction: a new one, or the one this store is bound to.
func (s *memoryStore) inTx(ctx context.Context, work func(q *memorygen.Queries) error) error {
	if s.inside {
		return work(s.queries)
	}
	return s.immediate(ctx, func(scoped *memoryStore) error { return work(scoped.queries) })
}

// immediate runs work in a transaction that takes the file's write lock when it begins (BEGIN IMMEDIATE). A deferred
// transaction reads first and writes later: when another writer committed in between, the upgrade fails at once with
// SQLITE_BUSY_SNAPSHOT, which the busy timeout does not retry. Taking the lock first makes the writers queue instead.
// The lock is held while work runs, so work does database calls only: no embedding and no network call.
func (s *memoryStore) immediate(ctx context.Context, work func(scoped *memoryStore) error) (err error) {
	conn, err := s.handle.Conn(ctx)
	if err != nil {
		return storageError(err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && err == nil {
			err = storageError(closeErr)
		}
	}()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return storageError(err)
	}
	scoped := &memoryStore{handle: s.handle, queries: memorygen.New(conn), search: memoryfts.New(conn), inside: true}
	if err := work(scoped); err != nil {
		rollback(ctx, conn)
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		rollback(ctx, conn)
		return storageError(err)
	}
	return nil
}

// rollback ends the open transaction of the connection and reports nothing: it runs when the work already failed, and that
// error is the one the caller reports. The context is detached from cancellation, so a cancelled work still rolls back.
// When the rollback fails too, the connection is discarded, so the pool never hands out one still inside a transaction.
func rollback(ctx context.Context, conn *sql.Conn) {
	if _, err := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn }) // discards the connection; its error is the rollback's
	}
}

func insertChunks(ctx context.Context, q *memorygen.Queries, memoryID string, chunks []models.Chunk) error {
	for _, chunk := range chunks {
		err := q.InsertChunk(ctx, memorygen.InsertChunkParams{
			MemoryID: memoryID, Idx: int64(chunk.Index), Text: chunk.Text,
			Embedding: encodeVector(chunk.Embedding), Model: chunk.Model, Dim: int64(len(chunk.Embedding)),
		})
		if err != nil {
			return storageError(err)
		}
	}
	return nil
}

func toMemory(row memorygen.Memory) (models.Memory, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return models.Memory{}, storageError(fmt.Errorf("stored memory %s: %w", row.ID, err))
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return models.Memory{}, storageError(fmt.Errorf("stored memory %s: %w", row.ID, err))
	}
	memory, err := models.RestoreMemory(row.ID, row.Content, createdAt, updatedAt)
	if err != nil {
		return models.Memory{}, fmt.Errorf("%w: stored memory %s: %w", berrors.ErrMemoryStorage, row.ID, err)
	}
	return memory, nil
}

// ftsExpression turns free text into an FTS5 expression. Every word becomes a quoted phrase, so the operators a user
// types (OR, NOT, *, quotes, parentheses) are plain text, and the phrases are joined with OR so BM25 ranks the chunks
// by how many of the words they hold.
func ftsExpression(query string) string {
	words := strings.Fields(query)
	phrases := make([]string, 0, len(words))
	for _, word := range words {
		phrases = append(phrases, `"`+strings.ReplaceAll(word, `"`, `""`)+`"`)
	}
	return strings.Join(phrases, " OR ")
}

func validText(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

// encodeVector stores a vector as float32 values, little-endian. A nil vector is stored as NULL.
func encodeVector(vector []float32) []byte {
	if vector == nil {
		return nil
	}
	out := make([]byte, 4*len(vector))
	for i, value := range vector {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(value))
	}
	return out
}

func decodeVector(raw []byte) ([]float32, error) {
	if len(raw)%4 != 0 {
		return nil, fmt.Errorf("a vector of %d bytes is not made of float32 values", len(raw))
	}
	out := make([]float32, len(raw)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
	}
	return out, nil
}

func formatTime(value time.Time) string { return value.UTC().Format(timeLayout) }

func parseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(timeLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse time %q: %w", value, err)
	}
	return parsed, nil
}

func storageError(err error) error { return fmt.Errorf("%w: %w", berrors.ErrMemoryStorage, err) }

// GetStoredMemory returns the row as stored, without the domain checks. It fails with ErrMemoryNotFound.
func (s *memoryStore) GetStoredMemory(ctx context.Context, id string) (outbound.StoredMemory, error) {
	row, err := s.queries.GetMemory(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return outbound.StoredMemory{}, berrors.ErrMemoryNotFound
	}
	if err != nil {
		return outbound.StoredMemory{}, storageError(err)
	}
	return outbound.StoredMemory{ID: row.ID, Content: row.Content, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

// ListSessions returns up to limit sessions of the kind, the one written to last first, each with the text of its first user
// message. A session with no message comes last.
func (s *memoryStore) ListSessions(ctx context.Context, kind models.SessionKind, limit int) ([]models.SessionSummary, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.queries.ListSessionsOfKind(ctx, memorygen.ListSessionsOfKindParams{Kind: string(kind), MaxRows: int64(limit)})
	if err != nil {
		return nil, storageError(err)
	}
	summaries := make([]models.SessionSummary, 0, len(rows))
	for _, row := range rows {
		createdAt, err := parseTime(row.CreatedAt)
		if err != nil {
			return nil, storageError(fmt.Errorf("stored session %s: %w", row.ID, err))
		}
		session, err := models.RestoreSession(row.ID, models.SessionKind(row.Kind), createdAt)
		if err != nil {
			return nil, fmt.Errorf("%w: stored session %s: %w", berrors.ErrMemoryStorage, row.ID, err)
		}
		summaries = append(summaries, models.NewSessionSummary(session, row.FirstUser))
	}
	return summaries, nil
}
