package application

import (
	"context"
	"fmt"
	"sort"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// rankFusionK is the constant of reciprocal rank fusion; 60 is the value the method is usually run with.
	rankFusionK = 60
	// candidatePool is how many chunks each ranking contributes before fusion.
	candidatePool = 50
	defaultTopK   = 5
	maxTopK       = 50
)

// SearchMode says which rankings a search used.
type SearchMode string

const (
	// SearchHybrid merges the vector similarity ranking with the full-text ranking.
	SearchHybrid SearchMode = "hybrid"
	// SearchLexical uses the full-text ranking only: the bot has no embeddings, or they failed.
	SearchLexical SearchMode = "lexical"
)

// MemoryDeps are the collaborators of the memory and session use cases.
type MemoryDeps struct {
	Bots      outbound.BotRepository
	Stores    outbound.MemoryStores
	Embedders outbound.Embedders
	Clock     outbound.Clock
	IDs       outbound.IDGenerator
	// Chunking sizes the chunks; the zero value means models.DefaultChunkOptions.
	Chunking models.ChunkOptions
	// Actor says who makes the changes these deps record. The zero value records the user.
	Actor models.ChangeActor
}

// By returns the deps for the changes of an actor: the bot's own tools use the bot, the screens the user.
func (d MemoryDeps) By(actor models.ChangeActor) MemoryDeps {
	d.Actor = actor
	return d
}

// actor is the actor the deps record; the zero value is the user.
func (d MemoryDeps) actor() models.ChangeActor {
	if d.Actor == "" {
		return models.ActorUser
	}
	return d.Actor
}

// MemoryWrite is the result of saving or updating a memory. A failing embeddings model does not fail the write: the
// memory is stored lexical-only, Embedded is false and EmbedError says why.
type MemoryWrite struct {
	Memory     models.Memory
	Chunks     int
	Embedded   bool
	EmbedError error
}

// MemorySearch is the result of a memory search. Mode is hybrid only when at least one chunk with a vector made with the
// bot's current embeddings model ranked. EmbedError is set when the vector ranking could not run. StaleChunks counts the
// chunks of the bot without a vector for its current model: they were made with another model or never embedded, and
// are not ranked by vector. It is zero for a bot without an embeddings model.
type MemorySearch struct {
	Hits        []models.MemoryHit
	Mode        SearchMode
	EmbedError  error
	StaleChunks int
	// LabelError says the sources of the hits could not be read, so the hits carry no source. The hits are still returned and
	// are marked as possibly external.
	LabelError error
}

// SaveMemory stores a new memory of a bot.
type SaveMemory struct{ deps MemoryDeps }

// NewSaveMemory builds the use case.
func NewSaveMemory(deps MemoryDeps) *SaveMemory { return &SaveMemory{deps: deps} }

// Execute fails with ErrBotNotFound, ErrInvalidMemory or ErrMemoryStorage. An embeddings failure does not fail it. The
// memory and its change in the history are stored in one transaction.
func (u *SaveMemory) Execute(ctx context.Context, botID string, content string) (write MemoryWrite, err error) {
	memory, err := models.NewMemory(u.deps.IDs.NewID(), content, u.deps.Clock.Now())
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("save memory: %w", err)
	}
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("save memory: %w", err)
	}
	defer closeStore(store, &err)
	chunks, embedErr, err := indexMemory(ctx, u.deps, bot, memory.Content())
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("save memory: %w", err)
	}
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		if err := tx.CreateMemory(ctx, memory, chunks); err != nil {
			return fmt.Errorf("create memory: %w", err)
		}
		row, err := tx.GetStoredMemory(ctx, memory.ID())
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
			Entity: models.EntityMemory, Key: memory.ID(), Action: models.ActionCreate, After: snapshotMemory(row),
		})
		return err
	})
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("save memory: %w", err)
	}
	return MemoryWrite{Memory: memory, Chunks: len(chunks), Embedded: embedded(bot, embedErr), EmbedError: embedErr}, nil
}

// UpdateMemory replaces the content of a memory of a bot and re-indexes it.
type UpdateMemory struct{ deps MemoryDeps }

// NewUpdateMemory builds the use case.
func NewUpdateMemory(deps MemoryDeps) *UpdateMemory { return &UpdateMemory{deps: deps} }

// Execute fails with ErrBotNotFound, ErrMemoryNotFound, ErrInvalidMemory or ErrMemoryStorage. Invalid input changes
// nothing. The new content and its change in the history are stored in one transaction.
func (u *UpdateMemory) Execute(ctx context.Context, botID string, memoryID string, content string) (write MemoryWrite, err error) {
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	defer closeStore(store, &err)
	// The row is read as stored: a row that no longer validates can still be replaced, and its content is kept in the history.
	current, err := store.GetStoredMemory(ctx, memoryID)
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	createdAt, err := parseInstant(current.CreatedAt)
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	// The new content is validated, and trimmed, before any embedding is computed.
	probe, err := models.NewMemory(memoryID, content, u.deps.Clock.Now())
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	chunks, embedErr, err := indexMemory(ctx, u.deps, bot, probe.Content())
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	var revised models.Memory
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		before, err := tx.GetStoredMemory(ctx, memoryID)
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		next, err := models.RestoreMemory(memoryID, probe.Content(), createdAt, u.deps.Clock.Now())
		if err != nil {
			return fmt.Errorf("revise memory: %w", err)
		}
		if err := tx.ReplaceMemory(ctx, next, chunks); err != nil {
			return fmt.Errorf("replace memory: %w", err)
		}
		after, err := tx.GetStoredMemory(ctx, memoryID)
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		revised = next
		_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
			Entity: models.EntityMemory, Key: memoryID, Action: models.ActionUpdate,
			Before: snapshotMemory(before), After: snapshotMemory(after),
		})
		return err
	})
	if err != nil {
		return MemoryWrite{}, fmt.Errorf("update memory: %w", err)
	}
	return MemoryWrite{Memory: revised, Chunks: len(chunks), Embedded: embedded(bot, embedErr), EmbedError: embedErr}, nil
}

// DeleteMemory removes a memory of a bot.
type DeleteMemory struct{ deps MemoryDeps }

// NewDeleteMemory builds the use case.
func NewDeleteMemory(deps MemoryDeps) *DeleteMemory { return &DeleteMemory{deps: deps} }

// Execute fails with ErrBotNotFound or ErrMemoryNotFound. The deletion and its change in the history are stored in one
// transaction; the change keeps the last state of the memory.
func (u *DeleteMemory) Execute(ctx context.Context, botID string, memoryID string) (err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return fmt.Errorf("delete memory: %w", err)
	}
	defer closeStore(store, &err)
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		current, err := tx.GetStoredMemory(ctx, memoryID)
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		// A folder source's file memories go with it: each one is deleted, with its change, before the folder.
		if err := deleteFolderFiles(ctx, tx, u.deps, memoryID); err != nil {
			return err
		}
		if err := tx.DeleteMemory(ctx, memoryID); err != nil {
			return fmt.Errorf("delete memory: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
			Entity: models.EntityMemory, Key: memoryID, Action: models.ActionDelete, Before: snapshotMemory(current),
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("delete memory: %w", err)
	}
	return nil
}

// ListMemories returns the memories of a bot, most recently changed first.
type ListMemories struct{ deps MemoryDeps }

// NewListMemories builds the use case.
func NewListMemories(deps MemoryDeps) *ListMemories { return &ListMemories{deps: deps} }

// Execute fails with ErrBotNotFound.
func (u *ListMemories) Execute(ctx context.Context, botID string) (memories []models.Memory, err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return nil, fmt.Errorf("list memories: %w", err)
	}
	defer closeStore(store, &err)
	memories, err = store.ListMemories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list memories: %w", err)
	}
	return memories, nil
}

// SearchMemory recalls the chunks of a bot's memory that best match a query.
type SearchMemory struct{ deps MemoryDeps }

// NewSearchMemory builds the use case.
func NewSearchMemory(deps MemoryDeps) *SearchMemory { return &SearchMemory{deps: deps} }

// Execute fuses the full-text ranking with the vector ranking (cosine over the chunks made with the bot's current
// embeddings model) by reciprocal rank fusion. Without embeddings, without a chunk made with the current model, or when
// the embedder fails, the answer is lexical and EmbedError says why. topK defaults to 5 and is capped at 50.
func (u *SearchMemory) Execute(ctx context.Context, botID string, query string, topK int) (result MemorySearch, err error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return MemorySearch{}, fmt.Errorf("search memory: %w: the query is required", berrors.ErrInvalidMemory)
	}
	topK = clampTopK(topK)
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return MemorySearch{}, fmt.Errorf("search memory: %w", err)
	}
	defer closeStore(store, &err)

	lexical, err := store.MatchChunks(ctx, query, candidatePool)
	if err != nil {
		return MemorySearch{}, fmt.Errorf("search memory: %w", err)
	}
	// The vector ranking comes first so that it wins ties in the fusion. Only chunks made with the current model are
	// loaded; the others are counted, and the query is embedded only when there is something to rank it against.
	var rankings [][]models.ChunkKey
	refs := map[models.ChunkKey]models.ChunkRef{}
	result.Mode = SearchLexical
	if !bot.Embedding().IsZero() {
		modelKey := bot.Embedding().Key()
		result.StaleChunks, err = store.CountStaleChunks(ctx, modelKey)
		if err != nil {
			return MemorySearch{}, fmt.Errorf("search memory: %w", err)
		}
		indexed, indexErr := store.IndexedChunks(ctx, modelKey)
		if indexErr != nil {
			return MemorySearch{}, fmt.Errorf("search memory: %w", indexErr)
		}
		if len(indexed) > 0 {
			vectors, embedErr := embedTexts(ctx, u.deps, bot, []string{query})
			if embedErr != nil {
				result.EmbedError = embedErr
			} else if ranked := rankBySimilarity(indexed, vectors[0], modelKey); len(ranked) > 0 {
				rankings = append(rankings, keysOfIndexed(ranked))
				for _, chunk := range ranked {
					refs[chunk.Key()] = chunk.ChunkRef
				}
				result.Mode = SearchHybrid
			}
		}
	}
	rankings = append(rankings, keysOfRefs(lexical))
	for _, ref := range lexical {
		refs[ref.Key()] = ref
	}

	for _, fused := range models.FuseRanks(rankFusionK, rankings...) {
		if len(result.Hits) == topK {
			break
		}
		ref := refs[fused.Key]
		result.Hits = append(result.Hits, models.MemoryHit{MemoryID: ref.MemoryID, Index: ref.Index, Text: ref.Text, Score: fused.Score})
	}
	if err := labelSources(ctx, store, result.Hits); err != nil {
		result.LabelError = err
	}
	if err := markWebRecall(ctx, u.deps, result.Hits, result.LabelError != nil); err != nil {
		return MemorySearch{}, fmt.Errorf("search memory: %w", err)
	}
	return result, nil
}

// markWebRecall marks the conversation of the run when a hit is a chunk of external content: a web page, or an issue or a request
// read through an integration. Its text came from outside, so the conversation has read external content. When the sources could
// not be read (unnamed), any hit may be such a chunk, so the conversation is marked. Outside a run there is no conversation and
// nothing is marked. The mark is written before the hits reach the model, and a failed mark fails the search, so the text is
// never seen unmarked.
func markWebRecall(ctx context.Context, deps MemoryDeps, hits []models.MemoryHit, unnamed bool) error {
	scope, ok := RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return nil
	}
	for _, hit := range hits {
		if unnamed || hit.Source.Kind().External() {
			return NewWebState(deps).Mark(context.WithoutCancel(ctx), scope.BotID, scope.SessionID)
		}
	}
	return nil
}

// openBotMemory reads the bot first, so an unknown id never reaches the filesystem, and then opens its file. The
// caller closes the store.
func openBotMemory(ctx context.Context, deps MemoryDeps, botID string) (models.Bot, outbound.MemoryStore, error) {
	bot, err := deps.Bots.GetBot(ctx, botID)
	if err != nil {
		return models.Bot{}, nil, fmt.Errorf("read bot: %w", err)
	}
	store, err := deps.Stores.Open(ctx, bot.ID())
	if err != nil {
		return models.Bot{}, nil, fmt.Errorf("%w: %w", berrors.ErrMemoryStorage, err)
	}
	return bot, store, nil
}

// closeStore releases the file. A close failure is reported only when nothing else failed.
func closeStore(store outbound.MemoryStore, err *error) {
	if closeErr := store.Close(); closeErr != nil && *err == nil {
		*err = fmt.Errorf("%w: close: %w", berrors.ErrMemoryStorage, closeErr)
	}
}

// indexMemory chunks the content and embeds the chunks with the bot's model. A failing embedder yields nil vectors
// and its error: the chunks are then stored lexical-only, so the memory is never lost to the embeddings.
func indexMemory(ctx context.Context, deps MemoryDeps, bot models.Bot, content string) (chunks []models.Chunk, embedErr error, err error) {
	texts, err := models.ChunkText(content, chunkOptions(deps))
	if err != nil {
		return nil, nil, fmt.Errorf("chunk memory: %w", err)
	}
	vectors, embedErr := embedTexts(ctx, deps, bot, texts)
	if embedErr != nil {
		vectors = nil
	}
	chunks = make([]models.Chunk, 0, len(texts))
	for i, text := range texts {
		chunk := models.Chunk{Index: i, Text: text}
		if vectors != nil {
			chunk.Embedding = vectors[i]
			chunk.Model = bot.Embedding().Key()
		}
		chunks = append(chunks, chunk)
	}
	return chunks, embedErr, nil
}

// indexFolderText indexes one text of a folder. Once the embeddings endpoint failed for an earlier text of the same ingest (endpointDown),
// the text is stored lexical-only without asking the endpoint again: a folder of many files does not wait for each file to fail.
func indexFolderText(ctx context.Context, deps MemoryDeps, bot models.Bot, content string, endpointDown bool) (chunks []models.Chunk, embedErr error, err error) {
	if !endpointDown {
		return indexMemory(ctx, deps, bot, content)
	}
	texts, err := models.ChunkText(content, chunkOptions(deps))
	if err != nil {
		return nil, nil, fmt.Errorf("chunk memory: %w", err)
	}
	chunks = make([]models.Chunk, 0, len(texts))
	for i, text := range texts {
		chunks = append(chunks, models.Chunk{Index: i, Text: text})
	}
	return chunks, nil, nil
}

// embedTexts returns one vector per text, computed with the bot's embeddings model. A bot without one gets nil and
// no error.
func embedTexts(ctx context.Context, deps MemoryDeps, bot models.Bot, texts []string) ([][]float32, error) {
	if bot.Embedding().IsZero() {
		return nil, nil
	}
	embedder, err := deps.Embedders.For(ctx, bot.Embedding())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", berrors.ErrEmbedding, err)
	}
	vectors, err := embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", berrors.ErrEmbedding, err)
	}
	if len(vectors) != len(texts) {
		return nil, fmt.Errorf("%w: %d vectors for %d texts", berrors.ErrEmbedding, len(vectors), len(texts))
	}
	for _, vector := range vectors {
		if len(vector) == 0 || len(vector) != len(vectors[0]) {
			return nil, fmt.Errorf("%w: the vectors do not share one dimension", berrors.ErrEmbedding)
		}
	}
	return vectors, nil
}

// embedded reports whether the chunks of a write carry vectors.
func embedded(bot models.Bot, embedErr error) bool {
	return !bot.Embedding().IsZero() && embedErr == nil
}

// rankBySimilarity keeps the chunks made with the given model and dimension that point the same way as the query,
// best first. Ties are broken by memory id and chunk index, so the order is deterministic.
func rankBySimilarity(chunks []models.IndexedChunk, query []float32, modelKey string) []models.IndexedChunk {
	type scored struct {
		chunk models.IndexedChunk
		score float64
	}
	var hits []scored
	for _, chunk := range chunks {
		if chunk.Model != modelKey {
			continue
		}
		score, ok := models.Cosine(query, chunk.Embedding)
		if !ok || score <= 0 {
			continue
		}
		hits = append(hits, scored{chunk: chunk, score: score})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].chunk.MemoryID != hits[j].chunk.MemoryID {
			return hits[i].chunk.MemoryID < hits[j].chunk.MemoryID
		}
		return hits[i].chunk.Index < hits[j].chunk.Index
	})
	if len(hits) > candidatePool {
		hits = hits[:candidatePool]
	}
	out := make([]models.IndexedChunk, 0, len(hits))
	for _, hit := range hits {
		out = append(out, hit.chunk)
	}
	return out
}

func keysOfIndexed(chunks []models.IndexedChunk) []models.ChunkKey {
	keys := make([]models.ChunkKey, 0, len(chunks))
	for _, chunk := range chunks {
		keys = append(keys, chunk.Key())
	}
	return keys
}

func keysOfRefs(refs []models.ChunkRef) []models.ChunkKey {
	keys := make([]models.ChunkKey, 0, len(refs))
	for _, ref := range refs {
		keys = append(keys, ref.Key())
	}
	return keys
}

func clampTopK(topK int) int {
	switch {
	case topK <= 0:
		return defaultTopK
	case topK > maxTopK:
		return maxTopK
	default:
		return topK
	}
}

func chunkOptions(deps MemoryDeps) models.ChunkOptions {
	if deps.Chunking.MaxChars == 0 {
		return models.DefaultChunkOptions()
	}
	return deps.Chunking
}
