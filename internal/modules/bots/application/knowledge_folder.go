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

// FolderFileText is one file a folder source keeps: its name under the folder and its text.
type FolderFileText struct {
	Name    string
	Content string
}

// IngestKnowledgeFolder stores a folder as a source. The folder source is a memory that lists its files; each file is a memory
// of its own, linked to the folder, so a search names the file it came from.
type IngestKnowledgeFolder struct {
	deps      MemoryDeps
	knowledge *IngestKnowledge
}

// NewIngestKnowledgeFolder builds the use case.
func NewIngestKnowledgeFolder(deps MemoryDeps) *IngestKnowledgeFolder {
	return &IngestKnowledgeFolder{deps: deps, knowledge: NewIngestKnowledge(deps)}
}

// indexedFile is a file of a folder source with its text cut to the memory bound and its chunks.
type indexedFile struct {
	name    string
	content string
	chunks  []models.Chunk
}

// Execute stores the folder at locator (its real path) with the files given. Ingesting the folder again replaces it: each file
// memory is replaced, and a file that is gone disappears. A file longer than MaxKnowledgeLength characters keeps its first
// characters, and the result counts them. It fails with ErrInvalidKnowledge when no file is given or a file has no text,
// ErrKnowledgeLimit when the folder is new and the bot keeps its sources already, or ErrMemoryStorage. The folder's memories
// and the change history are written in one transaction.
func (u *IngestKnowledgeFolder) Execute(ctx context.Context, botID string, locator string, files []FolderFileText) (write KnowledgeWrite, err error) {
	locator, err = models.KnowledgeLocator(models.KnowledgeFolder, locator)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
	}
	if len(files) == 0 {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w: the folder holds no file to keep", berrors.ErrInvalidKnowledge)
	}
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
	}
	defer closeStore(store, &err)
	if err := checkKnowledgeRoom(ctx, store, models.KnowledgeFolder, locator, ""); err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
	}

	// The chunks of every memory are computed before the transaction, which only holds the file for the writes.
	names := make([]string, 0, len(files))
	kept := make([]indexedFile, 0, len(files))
	for _, file := range files {
		content := strings.TrimSpace(file.Content)
		if content == "" {
			return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w: the file %s has no text", berrors.ErrInvalidKnowledge, file.Name)
		}
		if runes := []rune(content); len(runes) > models.MaxKnowledgeLength {
			content = strings.TrimSpace(string(runes[:models.MaxKnowledgeLength]))
			write.CutFiles++
		}
		chunks, embedErr, err := indexFolderText(ctx, u.deps, bot, content, write.EmbedError != nil)
		if err != nil {
			return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
		}
		if embedErr != nil && write.EmbedError == nil {
			write.EmbedError = embedErr
		}
		names = append(names, file.Name)
		kept = append(kept, indexedFile{name: file.Name, content: content, chunks: chunks})
		write.Chunks += len(chunks)
	}
	manifest := folderManifest(locator, names)
	manifestChunks, embedErr, err := indexFolderText(ctx, u.deps, bot, manifest, write.EmbedError != nil)
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
	}
	if embedErr != nil && write.EmbedError == nil {
		write.EmbedError = embedErr
	}
	write.Chunks += len(manifestChunks)

	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		existing, err := tx.FindKnowledgeSource(ctx, models.KnowledgeFolder, locator)
		switch {
		case err == nil:
			if err := deleteFolderFiles(ctx, tx, u.deps, existing.ID()); err != nil {
				return err
			}
			if err := u.knowledge.replaceSource(ctx, tx, existing, manifest, manifestChunks, &write); err != nil {
				return err
			}
		case errors.Is(err, berrors.ErrKnowledgeNotFound):
			if err := u.knowledge.addSource(ctx, tx, models.KnowledgeFolder, locator, manifest, manifestChunks, &write); err != nil {
				return err
			}
		default:
			return fmt.Errorf("read knowledge source: %w", err)
		}
		for _, file := range kept {
			if err := u.keepFile(ctx, tx, write.Source.ID(), file); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return KnowledgeWrite{}, fmt.Errorf("ingest folder: %w", err)
	}
	write.Files = len(kept)
	write.Embedded = embedded(bot, write.EmbedError)
	return write, nil
}

// keepFile stores the memory of one file of the folder, linked to it, and records the change.
func (u *IngestKnowledgeFolder) keepFile(ctx context.Context, tx outbound.MemoryChangeStore, folderID string, file indexedFile) error {
	memory, err := models.NewMemory(u.deps.IDs.NewID(), file.content, u.deps.Clock.Now())
	if err != nil {
		return fmt.Errorf("new memory of %s: %w", file.name, err)
	}
	if err := tx.CreateMemory(ctx, memory, file.chunks); err != nil {
		return fmt.Errorf("create memory of %s: %w", file.name, err)
	}
	if err := tx.InsertKnowledgeFolderFile(ctx, folderID, models.FolderFile{MemoryID: memory.ID(), Name: file.name}); err != nil {
		return fmt.Errorf("record file %s of the folder: %w", file.name, err)
	}
	row, err := tx.GetStoredMemory(ctx, memory.ID())
	if err != nil {
		return fmt.Errorf("read memory: %w", err)
	}
	_, err = recordChange(ctx, tx, u.deps, models.ChangeSpec{
		Entity: models.EntityMemory, Key: memory.ID(), Action: models.ActionCreate, After: snapshotMemory(row),
	})
	return err
}

// deleteFolderFiles deletes the memory of every file of the folder, each with its change. The folder's own memory is left alone.
func deleteFolderFiles(ctx context.Context, tx outbound.MemoryChangeStore, deps MemoryDeps, folderID string) error {
	files, err := tx.ListKnowledgeFolderFiles(ctx, folderID)
	if err != nil {
		return fmt.Errorf("list the files of the folder: %w", err)
	}
	for _, file := range files {
		before, err := tx.GetStoredMemory(ctx, file.MemoryID)
		if err != nil {
			return fmt.Errorf("read memory: %w", err)
		}
		if err := tx.DeleteMemory(ctx, file.MemoryID); err != nil {
			return fmt.Errorf("delete memory: %w", err)
		}
		_, err = recordChange(ctx, tx, deps, models.ChangeSpec{
			Entity: models.EntityMemory, Key: file.MemoryID, Action: models.ActionDelete, Before: snapshotRemovedMemory(before, nil, true),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// folderManifest is the text of a folder source's own memory: the folder and the names of its files, so a search finds them too.
func folderManifest(locator string, names []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "folder: %s\nfiles:\n", locator)
	for _, name := range names {
		fmt.Fprintf(&b, "- %s\n", name)
	}
	text := strings.TrimRight(b.String(), "\n")
	if runes := []rune(text); len(runes) > models.MaxKnowledgeLength {
		text = string(runes[:models.MaxKnowledgeLength])
	}
	return text
}
