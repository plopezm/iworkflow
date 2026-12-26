package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits of the history listing.
const (
	defaultChangeLimit = 50
	maxChangeLimit     = 200
)

// memorySnapshot is the state of a memory kept in the history. Times are RFC 3339 in UTC, so a snapshot read back from
// the file encodes to the same text.
type memorySnapshot struct {
	ID        string `json:"id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Source is the knowledge source the memory was, when a removal keeps it; FolderFile marks a file of a folder source.
	Source     *sourceSnapshot `json:"source,omitempty"`
	FolderFile bool            `json:"folder_file,omitempty"`
}

// sourceSnapshot is the kind and the locator of a knowledge source, as a removal keeps them: a web source keeps its address.
type sourceSnapshot struct {
	Kind    string `json:"kind"`
	Locator string `json:"locator"`
}

// skillSnapshot is the state of a skill kept in the history. The timeout is in whole seconds, as the file stores it.
type skillSnapshot struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Kind           string   `json:"kind"`
	Instructions   string   `json:"instructions"`
	Command        []string `json:"command"`
	InputSchema    string   `json:"input_schema"`
	TimeoutSeconds int64    `json:"timeout_seconds"`
	UpdatedAt      string   `json:"updated_at"`
}

// snapshotMemory encodes a memory row as the history keeps it: the text of its columns, as the file holds it. The rows are
// read from the file, not rebuilt from the domain, so a snapshot compares equal to the row it describes.
func snapshotMemory(row outbound.StoredMemory) string {
	return encodeSnapshot(memorySnapshot{ID: row.ID, Content: row.Content, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
}

// snapshotRemovedMemory encodes a memory that is removed with its source (see snapshotMemory). The source keeps its kind and locator;
// folderFile marks a file of a folder, whose link to the folder is not part of the snapshot.
func snapshotRemovedMemory(row outbound.StoredMemory, source *models.KnowledgeSource, folderFile bool) string {
	snapshot := memorySnapshot{ID: row.ID, Content: row.Content, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, FolderFile: folderFile}
	if source != nil {
		snapshot.Source = &sourceSnapshot{Kind: string(source.Kind()), Locator: source.Locator()}
	}
	return encodeSnapshot(snapshot)
}

// decodeMemorySnapshot reads a memory snapshot as the history keeps it.
func decodeMemorySnapshot(state string) (memorySnapshot, error) {
	var snapshot memorySnapshot
	if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
		return memorySnapshot{}, fmt.Errorf("%w: memory snapshot: %w", berrors.ErrMemoryStorage, err)
	}
	return snapshot, nil
}

// refuseFolderUndo refuses the undo of a folder's removal. The files of a folder are linked to it, and that link is not part of a
// memory's snapshot, so the files would come back unlinked. The folder is added again instead.
func refuseFolderUndo(target models.Change, plan revertPlan) error {
	if target.Entity() != models.EntityMemory || target.Action() != models.ActionDelete || plan.desired == "" {
		return nil
	}
	snapshot, err := decodeMemorySnapshot(plan.desired)
	if err != nil {
		return err
	}
	if snapshot.Source != nil && snapshot.Source.Kind == string(models.KnowledgeFolder) {
		return fmt.Errorf("%w: a folder is removed for good, so its removal cannot be undone: add the folder again", berrors.ErrInvalidChange)
	}
	// A file of a folder is not restored on its own, whether its folder was removed or added again: the folder's current
	// files are the ones the bot reads, so the refusal does not claim that the folder was removed.
	if snapshot.FolderFile {
		return fmt.Errorf("%w: a file of a folder cannot be restored on its own; the folder's current files are the ones the bot reads", berrors.ErrInvalidChange)
	}
	return nil
}

// restoreSource records again the knowledge source a restored memory was, when its snapshot names one. The bot keeps a limited number
// of sources, so an undo that would pass the limit is refused.
func restoreSource(ctx context.Context, tx outbound.MemoryChangeStore, memoryID string, state string) error {
	snapshot, err := decodeMemorySnapshot(state)
	if err != nil {
		return err
	}
	if snapshot.Source == nil {
		return nil
	}
	count, err := tx.CountKnowledgeSources(ctx)
	if err != nil {
		return fmt.Errorf("count knowledge sources: %w", err)
	}
	if count >= models.MaxKnowledgeSources {
		return fmt.Errorf("%w: the bot keeps %d knowledge sources; remove one before undoing this removal", berrors.ErrKnowledgeLimit, models.MaxKnowledgeSources)
	}
	source, err := models.NewKnowledgeSource(memoryID, models.KnowledgeKind(snapshot.Source.Kind), snapshot.Source.Locator)
	if err != nil {
		return fmt.Errorf("restore knowledge source: %w", err)
	}
	switch _, err := tx.FindKnowledgeSource(ctx, source.Kind(), source.Locator()); {
	case err == nil:
		return fmt.Errorf("%w: %s was added again since it was removed, so there is nothing to restore", berrors.ErrInvalidChange, source.Locator())
	case !errors.Is(err, berrors.ErrKnowledgeNotFound):
		return fmt.Errorf("find knowledge source: %w", err)
	}
	if err := tx.InsertKnowledgeSource(ctx, source); err != nil {
		return fmt.Errorf("record knowledge source: %w", err)
	}
	return nil
}

// restoreMemory decodes a memory snapshot through the domain constructor. A snapshot that breaks a rule the domain
// enforces now (a content too long, say) is refused with ErrInvalidMemory: it is not written, so nothing is lost.
func restoreMemory(state string) (models.Memory, error) {
	var snapshot memorySnapshot
	if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
		return models.Memory{}, fmt.Errorf("%w: memory snapshot: %w", berrors.ErrMemoryStorage, err)
	}
	createdAt, err := parseInstant(snapshot.CreatedAt)
	if err != nil {
		return models.Memory{}, err
	}
	updatedAt, err := parseInstant(snapshot.UpdatedAt)
	if err != nil {
		return models.Memory{}, err
	}
	memory, err := models.RestoreMemory(snapshot.ID, snapshot.Content, createdAt, updatedAt)
	if err != nil {
		return models.Memory{}, fmt.Errorf("restore memory snapshot: %w", err)
	}
	return memory, nil
}

// snapshotSkill encodes a skill row as the history keeps it (see snapshotMemory).
func snapshotSkill(row outbound.StoredSkill) string {
	return encodeSnapshot(skillSnapshot{
		Name: row.Name, Description: row.Description, Kind: row.Kind, Instructions: row.Instructions,
		Command: row.Command, InputSchema: row.InputSchema, TimeoutSeconds: row.TimeoutSeconds, UpdatedAt: row.UpdatedAt,
	})
}

// restoreSkill decodes a skill snapshot through the domain constructor for stored rows. A snapshot that no longer validates
// is refused with ErrInvalidSkill, as restoreMemory does.
func restoreSkill(state string) (models.Skill, error) {
	var snapshot skillSnapshot
	if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
		return models.Skill{}, fmt.Errorf("%w: skill snapshot: %w", berrors.ErrMemoryStorage, err)
	}
	updatedAt, err := parseInstant(snapshot.UpdatedAt)
	if err != nil {
		return models.Skill{}, err
	}
	skill, err := models.RestoreSkill(models.SkillSpec{
		Name: snapshot.Name, Description: snapshot.Description, Kind: models.SkillKind(snapshot.Kind),
		Instructions: snapshot.Instructions, Command: snapshot.Command, InputSchema: snapshot.InputSchema,
		Timeout: time.Duration(snapshot.TimeoutSeconds) * time.Second,
	}, updatedAt)
	if err != nil {
		return models.Skill{}, fmt.Errorf("restore skill snapshot: %w", err)
	}
	return skill, nil
}

func encodeSnapshot(value any) string {
	// The snapshot structs hold only strings, integers and string slices, which encoding/json always accepts, so the
	// error cannot occur.
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// parseInstant reads a time of a snapshot, as the file writes it (RFC 3339 with nanoseconds, UTC).
func parseInstant(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: snapshot time %q: %w", berrors.ErrMemoryStorage, value, err)
	}
	return parsed, nil
}

// storedTimeLayout is the text the file keeps times in: fixed width, nine fractional digits, UTC.
const storedTimeLayout = "2006-01-02T15:04:05.000000000Z"

// sameState reports whether two snapshots of an entity describe the same state. The history has kept snapshots in two
// formats: the earlier one trims trailing zeros from the times and writes an empty command as null, the current one keeps
// the file's text. Both are compared in one canonical form, so an entry of the earlier format matches the row it describes,
// while a difference in content still does not match.
func sameState(entity models.ChangeEntity, a string, b string) (bool, error) {
	if a == "" || b == "" {
		return a == b, nil
	}
	canonicalA, err := canonicalState(entity, a)
	if err != nil {
		return false, err
	}
	canonicalB, err := canonicalState(entity, b)
	if err != nil {
		return false, err
	}
	return canonicalA == canonicalB, nil
}

// canonicalState rewrites a snapshot in the canonical form: times in the file's fixed-width text, and an absent command
// as an empty list.
func canonicalState(entity models.ChangeEntity, state string) (string, error) {
	switch entity {
	case models.EntityMemory:
		var snapshot memorySnapshot
		if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
			return "", fmt.Errorf("%w: memory snapshot: %w", berrors.ErrMemoryStorage, err)
		}
		createdAt, err := parseInstant(snapshot.CreatedAt)
		if err != nil {
			return "", err
		}
		updatedAt, err := parseInstant(snapshot.UpdatedAt)
		if err != nil {
			return "", err
		}
		snapshot.CreatedAt, snapshot.UpdatedAt = createdAt.UTC().Format(storedTimeLayout), updatedAt.UTC().Format(storedTimeLayout)
		// The source is the link of the memory, not its text: a revert compares the text and keeps the link it records.
		snapshot.Source = nil
		return encodeSnapshot(snapshot), nil
	case models.EntitySkill:
		var snapshot skillSnapshot
		if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
			return "", fmt.Errorf("%w: skill snapshot: %w", berrors.ErrMemoryStorage, err)
		}
		updatedAt, err := parseInstant(snapshot.UpdatedAt)
		if err != nil {
			return "", err
		}
		snapshot.UpdatedAt = updatedAt.UTC().Format(storedTimeLayout)
		if snapshot.Command == nil {
			snapshot.Command = []string{}
		}
		return encodeSnapshot(snapshot), nil
	}
	return "", fmt.Errorf("%w: the entity %q is unknown", berrors.ErrInvalidChange, entity)
}

// recordChange appends a change made now by the deps' actor, and restarts the count of turns since the bot last changed
// something: the reminder to persist what it learned is not due again yet. It runs inside the transaction of the change.
func recordChange(ctx context.Context, tx outbound.MemoryChangeStore, deps MemoryDeps, spec models.ChangeSpec) (models.Change, error) {
	spec.ID = deps.IDs.NewID()
	spec.Actor = deps.actor()
	change, err := models.NewChange(spec, deps.Clock.Now())
	if err != nil {
		return models.Change{}, fmt.Errorf("record change: %w", err)
	}
	if err := tx.RecordChange(ctx, change); err != nil {
		return models.Change{}, fmt.Errorf("record change: %w", err)
	}
	if err := tx.SetTurnsSinceChange(ctx, 0); err != nil {
		return models.Change{}, fmt.Errorf("record change: %w", err)
	}
	return change, nil
}

// ListChanges returns the history of a bot, the newest change first.
type ListChanges struct{ deps MemoryDeps }

// NewListChanges builds the use case.
func NewListChanges(deps MemoryDeps) *ListChanges { return &ListChanges{deps: deps} }

// Execute returns up to limit changes. A limit of zero or less means 50; the most it returns is 200. Fails with
// ErrBotNotFound or ErrMemoryStorage.
func (u *ListChanges) Execute(ctx context.Context, botID string, limit int) (changes []models.Change, err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return nil, fmt.Errorf("list changes: %w", err)
	}
	defer closeStore(store, &err)
	changes, err = store.ListChanges(ctx, clampChangeLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list changes: %w", err)
	}
	return changes, nil
}

func clampChangeLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultChangeLimit
	case limit > maxChangeLimit:
		return maxChangeLimit
	default:
		return limit
	}
}

// RevertChange undoes one change of a bot and records the undo as a change of its own. The undo runs only when the
// entity still holds the state the change left: when a later change touched it, the revert is refused with
// ErrRevertConflict and names that change, so the later work is never overwritten. A change is reverted at most once.
type RevertChange struct{ deps MemoryDeps }

// NewRevertChange builds the use case.
func NewRevertChange(deps MemoryDeps) *RevertChange { return &RevertChange{deps: deps} }

// Execute returns the change that records the revert. It fails with ErrBotNotFound, ErrChangeNotFound, ErrChangeReverted,
// ErrRevertConflict or ErrMemoryStorage, and changes nothing when it fails.
func (u *RevertChange) Execute(ctx context.Context, botID string, changeID string) (revert models.Change, err error) {
	bot, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return models.Change{}, fmt.Errorf("revert change: %w", err)
	}
	defer closeStore(store, &err)
	target, err := store.GetChange(ctx, changeID)
	if err != nil {
		return models.Change{}, fmt.Errorf("revert change: %w", err)
	}
	plan, err := planRevert(target)
	if err != nil {
		return models.Change{}, fmt.Errorf("revert change: %w", err)
	}
	if err := refuseFolderUndo(target, plan); err != nil {
		return models.Change{}, fmt.Errorf("revert change: %w", err)
	}
	// The chunks of a restored memory are computed before the transaction, which only holds the file for the writes.
	var chunks []models.Chunk
	if target.Entity() == models.EntityMemory && plan.desired != "" {
		desired, err := restoreMemory(plan.desired)
		if err != nil {
			return models.Change{}, fmt.Errorf("revert change: %w", err)
		}
		// A failing embedder leaves the restored chunks lexical-only, as a save does; the revert does not fail on it.
		chunks, _, err = indexMemory(ctx, u.deps, bot, desired.Content())
		if err != nil {
			return models.Change{}, fmt.Errorf("revert change: %w", err)
		}
	}
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		fresh, err := tx.GetChange(ctx, changeID)
		if err != nil {
			return fmt.Errorf("read change: %w", err)
		}
		if fresh.Reverted() {
			return fmt.Errorf("%w: change %s was reverted by %s", berrors.ErrChangeReverted, fresh.ID(), fresh.RevertedBy())
		}
		current, err := currentState(ctx, tx, target.Entity(), target.Key())
		if err != nil {
			return fmt.Errorf("read entity state: %w", err)
		}
		same, err := sameState(target.Entity(), current, plan.expected)
		if err != nil {
			return err
		}
		if !same {
			later, err := tx.LatestChangeOf(ctx, target.Entity(), target.Key())
			if err != nil {
				return fmt.Errorf("read latest change: %w", err)
			}
			return fmt.Errorf("%w: %s %s changed after change %s; revert change %s first",
				berrors.ErrRevertConflict, target.Entity(), target.Key(), target.ID(), later.ID())
		}
		if err := applyState(ctx, tx, target.Entity(), target.Key(), plan.desired, current != "", chunks); err != nil {
			return fmt.Errorf("apply revert: %w", err)
		}
		change, err := recordChange(ctx, tx, u.deps, models.ChangeSpec{
			Entity: target.Entity(), Key: target.Key(), Action: plan.action,
			Before: current, After: plan.desired, Reverts: target.ID(),
		})
		if err != nil {
			return fmt.Errorf("record revert: %w", err)
		}
		if err := tx.MarkChangeReverted(ctx, target.ID(), change.ID()); err != nil {
			return fmt.Errorf("mark reverted: %w", err)
		}
		revert = change
		return nil
	})
	if err != nil {
		return models.Change{}, fmt.Errorf("revert change: %w", err)
	}
	return revert, nil
}

// revertPlan is what a revert expects to find and what it leaves. An empty state means the entity does not exist.
type revertPlan struct {
	expected string
	desired  string
	action   models.ChangeAction
}

// planRevert gives the undo of a change: a create is undone by a delete, an update by the update back, a delete by a
// create of the last state.
func planRevert(target models.Change) (revertPlan, error) {
	switch target.Action() {
	case models.ActionCreate:
		return revertPlan{expected: target.After(), desired: "", action: models.ActionDelete}, nil
	case models.ActionUpdate:
		return revertPlan{expected: target.After(), desired: target.Before(), action: models.ActionUpdate}, nil
	case models.ActionDelete:
		return revertPlan{expected: "", desired: target.Before(), action: models.ActionCreate}, nil
	}
	return revertPlan{}, fmt.Errorf("%w: the action %q cannot be reverted", berrors.ErrInvalidChange, target.Action())
}

// currentState returns the snapshot of the entity now, or the empty state when it does not exist.
func currentState(ctx context.Context, tx outbound.MemoryChangeStore, entity models.ChangeEntity, key string) (string, error) {
	switch entity {
	case models.EntityMemory:
		row, err := tx.GetStoredMemory(ctx, key)
		if errors.Is(err, berrors.ErrMemoryNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("read memory: %w", err)
		}
		// A memory that is a knowledge source keeps the source in its state, so a removal the revert records (a redo) keeps the
		// kind and the address of the source for the next undo.
		source, err := tx.GetKnowledgeSource(ctx, key)
		switch {
		case err == nil:
			return snapshotRemovedMemory(row, &source, false), nil
		case errors.Is(err, berrors.ErrKnowledgeNotFound):
			return snapshotMemory(row), nil
		default:
			return "", fmt.Errorf("read knowledge source: %w", err)
		}
	case models.EntitySkill:
		row, err := tx.GetStoredSkill(ctx, key)
		if errors.Is(err, berrors.ErrSkillNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("read skill: %w", err)
		}
		return snapshotSkill(row), nil
	}
	return "", fmt.Errorf("%w: the entity %q is unknown", berrors.ErrInvalidChange, entity)
}

// applyState writes the desired state of the entity: it is removed when the state is empty, and replaced or created
// otherwise, depending on whether the entity exists now.
func applyState(ctx context.Context, tx outbound.MemoryChangeStore, entity models.ChangeEntity, key string, desired string, exists bool, chunks []models.Chunk) error {
	switch entity {
	case models.EntityMemory:
		if desired == "" {
			if err := tx.DeleteMemory(ctx, key); err != nil {
				return fmt.Errorf("delete memory: %w", err)
			}
			return nil
		}
		memory, err := restoreMemory(desired)
		if err != nil {
			return fmt.Errorf("restore memory: %w", err)
		}
		if exists {
			if err := tx.ReplaceMemory(ctx, memory, chunks); err != nil {
				return fmt.Errorf("replace memory: %w", err)
			}
			return nil
		}
		if err := tx.CreateMemory(ctx, memory, chunks); err != nil {
			return fmt.Errorf("create memory: %w", err)
		}
		return restoreSource(ctx, tx, memory.ID(), desired)
	case models.EntitySkill:
		if desired == "" {
			if err := tx.DeleteSkill(ctx, key); err != nil {
				return fmt.Errorf("delete skill: %w", err)
			}
			return nil
		}
		skill, err := restoreSkill(desired)
		if err != nil {
			return fmt.Errorf("restore skill: %w", err)
		}
		if exists {
			if err := tx.ReplaceSkill(ctx, skill); err != nil {
				return fmt.Errorf("replace skill: %w", err)
			}
			return nil
		}
		if err := tx.CreateSkill(ctx, skill); err != nil {
			return fmt.Errorf("create skill: %w", err)
		}
		return nil
	}
	return fmt.Errorf("%w: the entity %q is unknown", berrors.ErrInvalidChange, entity)
}
