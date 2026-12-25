package application_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

var errDisk = errors.New("disk on fire")

// fixedClock always answers the same instant.
type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }

// fakeEmbedder returns a 3-dimensional vector: how often the words alpha, beta and gamma appear in the text.
// With fail set, every call fails.
type fakeEmbedder struct {
	fail  error
	calls int
}

func (e *fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls++
	if e.fail != nil {
		return nil, e.fail
	}
	out := make([][]float32, 0, len(texts))
	for _, text := range texts {
		lower := strings.ToLower(text)
		out = append(out, []float32{
			float32(strings.Count(lower, "alpha")),
			float32(strings.Count(lower, "beta")),
			float32(strings.Count(lower, "gamma")),
		})
	}
	return out, nil
}

// fakeEmbedders hands out one embedder for any model; it records the models asked for.
type fakeEmbedders struct {
	embedder *fakeEmbedder
	asked    []models.ModelRef
}

func (f *fakeEmbedders) For(_ context.Context, model models.ModelRef) (outbound.Embedder, error) {
	f.asked = append(f.asked, model)
	return f.embedder, nil
}

// fakeMemoryStores keeps one fakeMemoryStore per bot in memory and counts every file operation.
type fakeMemoryStores struct {
	// mu guards Open: concurrent sends open the bot's store at the same time, as the server does.
	mu         sync.Mutex
	stores     map[string]*fakeMemoryStore
	opened     []string
	deleted    []string
	failOpen   error
	failDelete error
	// onDelete runs before a file removal, so tests can observe the state of the bot repository at that moment.
	onDelete func(botID string)

	// failOpenCall, when set with failOpen, makes only that call of Open (1-based) fail.
	failOpenCall int
	// failSearch is set on every store the fake opens: its full-text search fails with it.
	failSearch error
	// failWebRead is set on every store the fake opens: marking a web read fails with it.
	failWebRead error
}

func newFakeMemoryStores() *fakeMemoryStores {
	return &fakeMemoryStores{stores: map[string]*fakeMemoryStore{}}
}

func (f *fakeMemoryStores) Open(_ context.Context, botID string) (outbound.MemoryStore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, botID)
	if f.failOpen != nil && (f.failOpenCall == 0 || f.failOpenCall == len(f.opened)) {
		return nil, f.failOpen
	}
	store, ok := f.stores[botID]
	if !ok {
		store = newFakeMemoryStore()
		f.stores[botID] = store
	}
	store.failSearch = f.failSearch
	store.failWebRead = f.failWebRead
	return store, nil
}

func (f *fakeMemoryStores) Delete(_ context.Context, botID string) error {
	f.deleted = append(f.deleted, botID)
	if f.onDelete != nil {
		f.onDelete(botID)
	}
	if f.failDelete != nil {
		return f.failDelete
	}
	delete(f.stores, botID)
	return nil
}

// fakeMemoryStore is an in-memory stand-in for the per-bot file. Its text matching counts shared words, which is
// enough for the use case tests; the real FTS5 ranking is covered by the integration tests.
type fakeMemoryStore struct {
	*fakeSkillStore
	// listSourcesErr, when set, is what ListKnowledgeSources fails with.
	listSourcesErr error
	memories       map[string]models.Memory
	chunks         map[string][]models.IndexedChunk
	sessions       map[string]models.Session
	messages       []models.MessageHit
	stored         []models.Message
	failWrite      error
	// afterAppend runs after each stored message, so a test can act between two steps of a send.
	afterAppend func(models.Message)
	// changes is the history, oldest first; turns is the learning counter.
	changes []models.Change
	turns   int
	// failRecord makes every change record fail with it.
	failRecord error

	// failSearch makes the full-text search fail.
	failSearch error
	// webReads are the sessions marked as having read web content; failWebRead makes the mark fail.
	webReads    map[string]bool
	failWebRead error
	// seenURLs are the addresses each session has seen, keyed by session and address.
	seenURLs map[string]bool
	// knowledge are the sources, keyed by the id of their memory.
	knowledge map[string]models.KnowledgeSource
}

func newFakeMemoryStore() *fakeMemoryStore {
	return &fakeMemoryStore{
		fakeSkillStore: newFakeSkillStore(),
		memories:       map[string]models.Memory{},
		chunks:         map[string][]models.IndexedChunk{},
		sessions:       map[string]models.Session{},
		webReads:       map[string]bool{},
		seenURLs:       map[string]bool{},
		knowledge:      map[string]models.KnowledgeSource{},
	}
}

// RecordSeenURLs implements outbound.MemoryStore.
func (s *fakeMemoryStore) RecordSeenURLs(_ context.Context, sessionID string, urls []string) error {
	for _, url := range urls {
		s.seenURLs[sessionID+"\x00"+url] = true
	}
	return nil
}

// SeenURL implements outbound.MemoryStore.
func (s *fakeMemoryStore) SeenURL(_ context.Context, sessionID string, url string) (bool, error) {
	return s.seenURLs[sessionID+"\x00"+url], nil
}

// MarkWebRead implements outbound.MemoryStore.
func (s *fakeMemoryStore) MarkWebRead(_ context.Context, sessionID string) error {
	if s.failWebRead != nil {
		return s.failWebRead
	}
	s.webReads[sessionID] = true
	return nil
}

// WebRead implements outbound.MemoryStore.
func (s *fakeMemoryStore) WebRead(_ context.Context, sessionID string) (bool, error) {
	return s.webReads[sessionID], nil
}

func (s *fakeMemoryStore) Close() error { return nil }

func (s *fakeMemoryStore) CreateMemory(_ context.Context, memory models.Memory, chunks []models.Chunk) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	if _, ok := s.memories[memory.ID()]; ok {
		return berrors.ErrMemoryStorage
	}
	s.memories[memory.ID()] = memory
	s.chunks[memory.ID()] = indexed(memory.ID(), chunks)
	return nil
}

func (s *fakeMemoryStore) ReplaceMemory(_ context.Context, memory models.Memory, chunks []models.Chunk) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	if _, ok := s.memories[memory.ID()]; !ok {
		return berrors.ErrMemoryNotFound
	}
	s.memories[memory.ID()] = memory
	s.chunks[memory.ID()] = indexed(memory.ID(), chunks)
	return nil
}

func (s *fakeMemoryStore) GetMemory(_ context.Context, id string) (models.Memory, error) {
	memory, ok := s.memories[id]
	if !ok {
		return models.Memory{}, berrors.ErrMemoryNotFound
	}
	return memory, nil
}

func (s *fakeMemoryStore) ListMemories(context.Context) ([]models.Memory, error) {
	out := make([]models.Memory, 0, len(s.memories))
	for _, memory := range s.memories {
		out = append(out, memory)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out, nil
}

func (s *fakeMemoryStore) DeleteMemory(_ context.Context, id string) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	if _, ok := s.memories[id]; !ok {
		return berrors.ErrMemoryNotFound
	}
	delete(s.memories, id)
	delete(s.chunks, id)
	delete(s.knowledge, id)
	return nil
}

// InsertKnowledgeSource implements outbound.MemoryStore. The table's rules: one source per memory and per kind and locator.
func (s *fakeMemoryStore) InsertKnowledgeSource(_ context.Context, source models.KnowledgeSource) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	if _, ok := s.knowledge[source.ID()]; ok {
		return berrors.ErrMemoryStorage
	}
	for _, other := range s.knowledge {
		if other.Kind() == source.Kind() && other.Locator() == source.Locator() {
			return berrors.ErrMemoryStorage
		}
	}
	s.knowledge[source.ID()] = source
	return nil
}

// FindKnowledgeSource implements outbound.MemoryStore.
func (s *fakeMemoryStore) FindKnowledgeSource(_ context.Context, kind models.KnowledgeKind, locator string) (models.KnowledgeSource, error) {
	for _, source := range s.knowledge {
		if source.Kind() == kind && source.Locator() == locator {
			return source, nil
		}
	}
	return models.KnowledgeSource{}, berrors.ErrKnowledgeNotFound
}

// GetKnowledgeSource implements outbound.MemoryStore.
func (s *fakeMemoryStore) GetKnowledgeSource(_ context.Context, id string) (models.KnowledgeSource, error) {
	source, ok := s.knowledge[id]
	if !ok {
		return models.KnowledgeSource{}, berrors.ErrKnowledgeNotFound
	}
	return source, nil
}

// ListKnowledgeSources implements outbound.MemoryStore.
func (s *fakeMemoryStore) ListKnowledgeSources(_ context.Context) ([]models.KnowledgeSource, error) {
	if s.listSourcesErr != nil {
		return nil, s.listSourcesErr
	}
	out := make([]models.KnowledgeSource, 0, len(s.knowledge))
	for _, source := range s.knowledge {
		out = append(out, source)
	}
	return out, nil
}

// CountKnowledgeSources implements outbound.MemoryStore.
func (s *fakeMemoryStore) CountKnowledgeSources(_ context.Context) (int, error) {
	return len(s.knowledge), nil
}

// InsertKnowledgeFolderFile implements outbound.MemoryStore. The fake keeps no folder files.
func (s *fakeMemoryStore) InsertKnowledgeFolderFile(_ context.Context, _ string, _ models.FolderFile) error {
	return nil
}

// ListKnowledgeFolderFiles implements outbound.MemoryStore. The fake keeps no folder files.
func (s *fakeMemoryStore) ListKnowledgeFolderFiles(_ context.Context, _ string) ([]models.FolderFile, error) {
	return nil, nil
}

// GetKnowledgeFolderFile implements outbound.MemoryStore. The fake keeps no folder files, so no memory is one.
func (s *fakeMemoryStore) GetKnowledgeFolderFile(_ context.Context, _ string) (models.FolderMember, error) {
	return models.FolderMember{}, berrors.ErrKnowledgeNotFound
}

func (s *fakeMemoryStore) IndexedChunks(_ context.Context, model string) ([]models.IndexedChunk, error) {
	var out []models.IndexedChunk
	for _, chunks := range s.chunks {
		for _, chunk := range chunks {
			if len(chunk.Embedding) > 0 && chunk.Model == model {
				out = append(out, chunk)
			}
		}
	}
	return out, nil
}

func (s *fakeMemoryStore) CountStaleChunks(_ context.Context, model string) (int, error) {
	stale := 0
	for _, chunks := range s.chunks {
		for _, chunk := range chunks {
			if len(chunk.Embedding) == 0 || chunk.Model != model {
				stale++
			}
		}
	}
	return stale, nil
}

func (s *fakeMemoryStore) MatchChunks(_ context.Context, query string, limit int) ([]models.ChunkRef, error) {
	if s.failSearch != nil {
		return nil, s.failSearch
	}
	type scored struct {
		ref   models.ChunkRef
		score int
	}
	var hits []scored
	for _, chunks := range s.chunks {
		for _, chunk := range chunks {
			if score := sharedWords(query, chunk.Text); score > 0 {
				hits = append(hits, scored{ref: models.ChunkRef{MemoryID: chunk.MemoryID, Index: chunk.Index, Text: chunk.Text}, score: score})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].ref.MemoryID != hits[j].ref.MemoryID {
			return hits[i].ref.MemoryID < hits[j].ref.MemoryID
		}
		return hits[i].ref.Index < hits[j].ref.Index
	})
	out := make([]models.ChunkRef, 0, len(hits))
	for _, hit := range hits {
		if len(out) == limit {
			break
		}
		out = append(out, hit.ref)
	}
	return out, nil
}

func (s *fakeMemoryStore) CreateSession(_ context.Context, session models.Session) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	s.sessions[session.ID()] = session
	return nil
}

func (s *fakeMemoryStore) GetSession(_ context.Context, id string) (models.Session, error) {
	session, ok := s.sessions[id]
	if !ok {
		return models.Session{}, berrors.ErrSessionNotFound
	}
	return session, nil
}

func (s *fakeMemoryStore) AppendMessage(_ context.Context, message models.Message) error {
	if s.failWrite != nil {
		return s.failWrite
	}
	s.stored = append(s.stored, message)
	s.messages = append(s.messages, models.MessageHit{
		SessionID: message.SessionID(), Kind: message.Kind(), Role: message.Role(), Content: message.Content(), CreatedAt: message.CreatedAt(),
	})
	if s.afterAppend != nil {
		s.afterAppend(message)
	}
	return nil
}

// ListMessages returns the last limit messages of the session, oldest first, like the SQLite store.
func (s *fakeMemoryStore) ListMessages(_ context.Context, sessionID string, limit int) ([]models.Message, error) {
	var out []models.Message
	for _, message := range s.stored {
		if message.SessionID() == sessionID {
			out = append(out, message)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (s *fakeMemoryStore) MatchMessages(_ context.Context, query string, limit int) ([]models.MessageHit, error) {
	var out []models.MessageHit
	for _, message := range s.messages {
		if sharedWords(query, message.Content) > 0 && (limit <= 0 || len(out) < limit) {
			out = append(out, message)
		}
	}
	return out, nil
}

func indexed(memoryID string, chunks []models.Chunk) []models.IndexedChunk {
	out := make([]models.IndexedChunk, 0, len(chunks))
	for _, chunk := range chunks {
		out = append(out, models.IndexedChunk{
			ChunkRef:  models.ChunkRef{MemoryID: memoryID, Index: chunk.Index, Text: chunk.Text},
			Model:     chunk.Model,
			Embedding: chunk.Embedding,
		})
	}
	return out
}

func sharedWords(query string, text string) int {
	words := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(text)) {
		words[word] = true
	}
	count := 0
	seen := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if words[word] && !seen[word] {
			seen[word] = true
			count++
		}
	}
	return count
}
