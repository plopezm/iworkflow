package application

import (
	"encoding/json"
	"fmt"
	"strconv"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// Keys of the fields a snapshot describes. The presentation names them; the keys are stable.
const (
	FieldContent     = "content"
	FieldName        = "name"
	FieldDescription = "description"
	FieldKind        = "kind"
	FieldInstruction = "instructions"
	FieldCommand     = "command"
	FieldInputSchema = "input_schema"
	FieldTimeout     = "timeout"
)

// ChangeField is one part of a snapshot a user reads: the text of a memory, or one property of a skill. Value is the text as
// the snapshot holds it; the presentation escapes it.
type ChangeField struct {
	Key   string
	Value string
}

// DescribeChangeState decodes a snapshot of a change into the fields a user reads, leaving out the empty ones. The empty state
// (the entity did not exist) describes nothing. A snapshot that does not decode fails with ErrMemoryStorage, and an unknown
// entity with ErrInvalidChange. It only reads: the undo itself is RevertChange.
func DescribeChangeState(entity models.ChangeEntity, state string) ([]ChangeField, error) {
	if state == "" {
		return nil, nil
	}
	switch entity {
	case models.EntityMemory:
		var snapshot memorySnapshot
		if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
			return nil, fmt.Errorf("%w: memory snapshot: %w", berrors.ErrMemoryStorage, err)
		}
		return nonEmpty([]ChangeField{{Key: FieldContent, Value: snapshot.Content}}), nil
	case models.EntitySkill:
		var snapshot skillSnapshot
		if err := json.Unmarshal([]byte(state), &snapshot); err != nil {
			return nil, fmt.Errorf("%w: skill snapshot: %w", berrors.ErrMemoryStorage, err)
		}
		command, err := json.Marshal(snapshot.Command)
		if err != nil {
			return nil, fmt.Errorf("%w: skill command: %w", berrors.ErrMemoryStorage, err)
		}
		if snapshot.Command == nil {
			command = nil
		}
		return nonEmpty([]ChangeField{
			{Key: FieldName, Value: snapshot.Name},
			{Key: FieldDescription, Value: snapshot.Description},
			{Key: FieldKind, Value: snapshot.Kind},
			{Key: FieldInstruction, Value: snapshot.Instructions},
			{Key: FieldCommand, Value: commandText(command)},
			{Key: FieldInputSchema, Value: snapshot.InputSchema},
			{Key: FieldTimeout, Value: timeoutText(snapshot.TimeoutSeconds)},
		}), nil
	}
	return nil, fmt.Errorf("%w: the entity %q is unknown", berrors.ErrInvalidChange, entity)
}

// commandText is the command as JSON, so the boundaries of its arguments show; an absent or empty command is no text.
func commandText(encoded []byte) string {
	if len(encoded) == 0 || string(encoded) == "[]" {
		return ""
	}
	return string(encoded)
}

// timeoutText is the timeout in seconds; zero means none is set.
func timeoutText(seconds int64) string {
	if seconds == 0 {
		return ""
	}
	return strconv.FormatInt(seconds, 10)
}

// nonEmpty keeps the fields that have a value.
func nonEmpty(fields []ChangeField) []ChangeField {
	kept := make([]ChangeField, 0, len(fields))
	for _, field := range fields {
		if field.Value != "" {
			kept = append(kept, field)
		}
	}
	return kept
}
