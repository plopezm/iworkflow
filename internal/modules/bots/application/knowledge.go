package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// KnowledgeUses are the use cases of the knowledge tool, built on the same deps.
type KnowledgeUses struct {
	Ingest *IngestKnowledge
	Folder *IngestKnowledgeFolder
	List   *ListKnowledge
	Remove *RemoveKnowledge
}

// NewKnowledgeUses builds the use cases. The deps should carry the bot as their actor, so the changes are the bot's.
func NewKnowledgeUses(deps MemoryDeps) KnowledgeUses {
	return KnowledgeUses{
		Ingest: NewIngestKnowledge(deps), Folder: NewIngestKnowledgeFolder(deps),
		List: NewListKnowledge(deps), Remove: NewRemoveKnowledge(deps),
	}
}

// KnowledgeWrite is the result of ingesting a source. Replaced says the source existed and its chunks were replaced. Cut
// says the content was longer than MaxKnowledgeLength, so only its first characters were kept. Files is how many files a
// folder source kept, and CutFiles how many of them were cut. A failing embeddings model does not fail the ingest: the
// chunks are then lexical-only and EmbedError says why.
type KnowledgeWrite struct {
	Source     models.KnowledgeSource
	Chunks     int
	Replaced   bool
	Cut        bool
	Files      int
	CutFiles   int
	Embedded   bool
	EmbedError error
}

// IngestKnowledge stores a text or a web page as a source of the bot. Ingesting a source again replaces its chunks.
type IngestKnowledge struct{ deps MemoryDeps }

// NewIngestKnowledge builds the use case.
func NewIngestKnowledge(deps MemoryDeps) *IngestKnowledge { return &IngestKnowledge{deps: deps} }

// Execute stores the source. raw is the name of a text or the address of a web page (see models.KnowledgeLocator). The
// source's memory, its chunks and the change in the history are stored in one transaction. It fails with ErrBotNotFound,
// ErrInvalidKnowledge (nothing is stored), ErrKnowledgeLimit when the bot keeps MaxKnowledgeSources sources already and
// this one is new, or ErrMemoryStorage.
func (u *IngestKnowledge) Execute(ctx context.Context, botID string, kind models.KnowledgeKind, raw string, content string) (write KnowledgeWrite, err error) {
	return u.ingest(ctx, botID, kind, raw, "", content)
}

// ExecuteURL stores the text of a page read at final, its address after redirects. A source stored under the requested address
// before the page moved is replaced in place: it keeps that address. It fails as Execute does.
func (u *IngestKnowledge) ExecuteURL(ctx context.Context, botID string, requested string, final string, content string) (KnowledgeWrite, error) {
	return u.ingest(ctx, botID, models.KnowledgeURL, final, requested, content)
}

// ingest is Execute with the address the page was requested by, or "" when there is none.
func (u *IngestKnowledge) ingest(ctx context.Context, botID string, kind models.KnowledgeKind, raw string, alias string, content string) (write KnowledgeWrite, err error) {
	locator, err := models.KnowledgeLocator(kind, raw)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
	}
	if alias != "" {
		if alias, err = models.KnowledgeLocator(kind, alias); err != nil {
			return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
		}
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w: the content is required", berrors.ErrInvalidKnowledge)
	}
	if runes := []rune(content); len(runes) > models.MaxKnowledgeLength {
		content = strings.TrimSpace(string(runes[:models.MaxKnowledgeLength]))
		write.Cut = true
	}
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
	}
	defer closeStore(store, &err)
	// The room is checked before the text is embedded, so a refused source costs no embeddings.
	if err := checkKnowledgeRoom(ctx, store, kind, locator, alias); err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
	}
	// The chunks are computed before the transaction, which only holds the file for the writes.
	chunks, embedErr, err := indexMemory(ctx, u.deps, bot, content)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
	}
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		existing, err := tx.FindKnowledgeSource(ctx, kind, locator)
		if errors.Is(err, berrors.ErrKnowledgeNotFound) && alias != "" {
			existing, err = tx.FindKnowledgeSource(ctx, kind, alias)
		}
		switch {
		case err == nil:
			return u.replaceSource(ctx, tx, existing, content, chunks, &write)
		case errors.Is(err, berrors.ErrKnowledgeNotFound):
			return u.addSource(ctx, tx, kind, locator, content, chunks, &write)
		}
		return fmt.Errorf("read knowledge source: %w", err)
	})
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest knowledge: %w", err)
	}
	write.Chunks = len(chunks)
	write.Embedded = embedded(bot, embedErr)
	write.EmbedError = embedErr
	return write, nil
}

// checkKnowledgeRoom fails with ErrKnowledgeLimit when neither the source nor its alias is kept and the bot keeps MaxKnowledgeSources.
func checkKnowledgeRoom(ctx context.Context, store outbound.MemoryStore, kind models.KnowledgeKind, locator string, alias string) error {
	_, err := store.FindKnowledgeSource(ctx, kind, locator)
	if errors.Is(err, berrors.ErrKnowledgeNotFound) && alias != "" {
		_, err = store.FindKnowledgeSource(ctx, kind, alias)
	}
	if err == nil {
		return nil
	}
	if !errors.Is(err, berrors.ErrKnowledgeNotFound) {
		return fmt.Errorf("read knowledge source: %w", err)
	}
	count, err := store.CountKnowledgeSources(ctx)
	if err != nil {
		return fmt.Errorf("count knowledge sources: %w", err)
	}
	if count >= models.MaxKnowledgeSources {
		return fmt.Errorf("%w: the bot keeps %d knowledge sources; remove one before adding another", berrors.ErrKnowledgeLimit, models.MaxKnowledgeSources)
	}
	return nil
}

// replaceSource stores the new text of an existing source under its memory id.
func (u *IngestKnowledge) replaceSource(ctx context.Context, tx outbound.MemoryChangeStore, source models.KnowledgeSource, content string, chunks []models.Chunk, write *KnowledgeWrite) error {
	before, err := tx.GetStoredMemory(ctx, source.ID())
	if err != nil {
		return fmt.Errorf("read memory: %w", err)
	}
	createdAt, err := parseInstant(before.CreatedAt)
	if err != nil {
		return err
	}
	next, err := models.RestoreMemory(source.ID(), content, createdAt, u.deps.Clock.Now())
	if err != nil {
		return fmt.Errorf("revise memory: %w", err)
	}
	if err := tx.ReplaceMemory(ctx, next, chunks); err != nil {
		return fmt.Errorf("replace memory: %w", err)
	}
	after, err := tx.GetStoredMemory(ctx, source.ID())
	if err != nil {
		return fmt.Errorf("read memory: %w", err)
	}
	_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
		Entity: models.EntityMemory, Key: source.ID(), Action: models.ActionUpdate,
		Before: snapshotMemory(before), After: snapshotMemory(after),
	})
	if err != nil {
		return err
	}
	write.Source = source
	write.Replaced = true
	return nil
}

// addSource stores a new source: its memory, the source row and the change.
func (u *IngestKnowledge) addSource(ctx context.Context, tx outbound.MemoryChangeStore, kind models.KnowledgeKind, locator string, content string, chunks []models.Chunk, write *KnowledgeWrite) error {
	count, err := tx.CountKnowledgeSources(ctx)
	if err != nil {
		return fmt.Errorf("count knowledge sources: %w", err)
	}
	if count >= models.MaxKnowledgeSources {
		return fmt.Errorf("%w: the bot keeps %d knowledge sources; remove one before adding another", berrors.ErrKnowledgeLimit, models.MaxKnowledgeSources)
	}
	memory, err := models.NewMemory(u.deps.IDs.NewID(), content, u.deps.Clock.Now())
	if err != nil {
		return fmt.Errorf("new memory: %w", err)
	}
	if err := tx.CreateMemory(ctx, memory, chunks); err != nil {
		return fmt.Errorf("create memory: %w", err)
	}
	source, err := models.NewKnowledgeSource(memory.ID(), kind, locator)
	if err != nil {
		return fmt.Errorf("new knowledge source: %w", err)
	}
	if err := tx.InsertKnowledgeSource(ctx, source); err != nil {
		return fmt.Errorf("record knowledge source: %w", err)
	}
	row, err := tx.GetStoredMemory(ctx, memory.ID())
	if err != nil {
		return fmt.Errorf("read memory: %w", err)
	}
	_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
		Entity: models.EntityMemory, Key: memory.ID(), Action: models.ActionCreate, After: snapshotMemory(row),
	})
	if err != nil {
		return err
	}
	write.Source = source
	return nil
}

// ListKnowledge returns the sources of a bot, ordered by locator.
type ListKnowledge struct{ deps MemoryDeps }

// NewListKnowledge builds the use case.
func NewListKnowledge(deps MemoryDeps) *ListKnowledge { return &ListKnowledge{deps: deps} }

// Execute fails with ErrBotNotFound or ErrMemoryStorage.
func (u *ListKnowledge) Execute(ctx context.Context, botID string) (sources []models.KnowledgeSource, err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return nil, fmt.Errorf("list knowledge: %w", err)
	}
	defer closeStore(store, &err)
	sources, err = store.ListKnowledgeSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list knowledge: %w", err)
	}
	return sources, nil
}

// RemoveKnowledge deletes a source of a bot, with its memory and chunks. The deletion is a change in the history that keeps
// the last text of the source.
type RemoveKnowledge struct{ deps MemoryDeps }

// NewRemoveKnowledge builds the use case.
func NewRemoveKnowledge(deps MemoryDeps) *RemoveKnowledge { return &RemoveKnowledge{deps: deps} }

// Execute fails with ErrBotNotFound, ErrKnowledgeNotFound (a memory that is no source is not one) or ErrMemoryStorage.
func (u *RemoveKnowledge) Execute(ctx context.Context, botID string, id string) (removed models.KnowledgeSource, err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return models.KnowledgeSource{}, fmt.Errorf("remove knowledge: %w", err)
	}
	defer closeStore(store, &err)
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		source, err := tx.GetKnowledgeSource(ctx, id)
		if err != nil {
			return fmt.Errorf("read knowledge source: %w", err)
		}
		// A folder's files are memories of their own: each one is deleted, with its change, before the folder.
		if source.Kind() == models.KnowledgeFolder {
			if err := deleteFolderFiles(ctx, tx, u.deps, id); err != nil {
				return err
			}
		}
		current, err := tx.GetStoredMemory(ctx, id)
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		if err := tx.DeleteMemory(ctx, id); err != nil {
			return fmt.Errorf("delete memory: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
			Entity: models.EntityMemory, Key: id, Action: models.ActionDelete, Before: snapshotRemovedMemory(current, &source, false),
		})
		if err != nil {
			return err
		}
		removed = source
		return nil
	})
	if err != nil {
		return models.KnowledgeSource{}, fmt.Errorf("remove knowledge: %w", err)
	}
	return removed, nil
}

// labelSources names the source of each hit that belongs to one. A file of a folder source is named by its folder and by its
// file name. The sources are read once per search.
func labelSources(ctx context.Context, store outbound.MemoryStore, hits []models.MemoryHit) error {
	if len(hits) == 0 {
		return nil
	}
	sources, err := store.ListKnowledgeSources(ctx)
	if err != nil {
		return fmt.Errorf("read knowledge sources: %w", err)
	}
	byID := make(map[string]models.KnowledgeSource, len(sources))
	for _, source := range sources {
		byID[source.ID()] = source
	}
	for i := range hits {
		if source, ok := byID[hits[i].MemoryID]; ok {
			hits[i].Source = source
			continue
		}
		member, err := store.GetKnowledgeFolderFile(ctx, hits[i].MemoryID)
		if errors.Is(err, berrors.ErrKnowledgeNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read the folder of a memory: %w", err)
		}
		hits[i].Source = byID[member.FolderID]
		hits[i].File = member.Name
	}
	return nil
}
