package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memorygen"
)

// CreateSkill stores a new skill. The name is the key: a second skill with it changes nothing and fails with
// ErrSkillExists.
func (s *memoryStore) CreateSkill(ctx context.Context, skill models.Skill) error {
	command, err := encodeCommand(skill)
	if err != nil {
		return err
	}
	changed, err := s.queries.InsertSkill(ctx, memorygen.InsertSkillParams{
		Name: skill.Name(), Description: skill.Description(), Kind: string(skill.Kind()),
		Instructions: skill.Instructions(), Command: command, InputSchema: skill.InputSchema(),
		TimeoutSeconds: timeoutSeconds(skill), UpdatedAt: formatTime(skill.UpdatedAt()),
	})
	if err != nil {
		return storageError(err)
	}
	if changed == 0 {
		return berrors.ErrSkillExists
	}
	return nil
}

// ReplaceSkill stores the new content of an existing skill. It fails with ErrSkillNotFound.
func (s *memoryStore) ReplaceSkill(ctx context.Context, skill models.Skill) error {
	command, err := encodeCommand(skill)
	if err != nil {
		return err
	}
	changed, err := s.queries.UpdateSkill(ctx, memorygen.UpdateSkillParams{
		Description: skill.Description(), Kind: string(skill.Kind()), Instructions: skill.Instructions(),
		Command: command, InputSchema: skill.InputSchema(), TimeoutSeconds: timeoutSeconds(skill),
		UpdatedAt: formatTime(skill.UpdatedAt()), Name: skill.Name(),
	})
	if err != nil {
		return storageError(err)
	}
	if changed == 0 {
		return berrors.ErrSkillNotFound
	}
	return nil
}

// GetSkill fails with ErrSkillNotFound.
func (s *memoryStore) GetSkill(ctx context.Context, name string) (models.Skill, error) {
	row, err := s.queries.GetSkill(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Skill{}, berrors.ErrSkillNotFound
	}
	if err != nil {
		return models.Skill{}, storageError(err)
	}
	return toSkill(row)
}

// ListSkills returns the skills ordered by name. A row that no longer validates is left out and its name is returned in
// unavailable, also ordered by name, so one broken row never fails the whole list.
func (s *memoryStore) ListSkills(ctx context.Context) ([]models.Skill, []string, error) {
	rows, err := s.queries.ListSkills(ctx)
	if err != nil {
		return nil, nil, storageError(err)
	}
	skills := make([]models.Skill, 0, len(rows))
	var unavailable []string
	for _, row := range rows {
		skill, convertErr := toSkill(row)
		if convertErr != nil {
			unavailable = append(unavailable, row.Name)
			continue
		}
		skills = append(skills, skill)
	}
	return skills, unavailable, nil
}

// DeleteSkill removes a skill. It fails with ErrSkillNotFound.
func (s *memoryStore) DeleteSkill(ctx context.Context, name string) error {
	changed, err := s.queries.DeleteSkill(ctx, name)
	if err != nil {
		return storageError(err)
	}
	if changed == 0 {
		return berrors.ErrSkillNotFound
	}
	return nil
}

// encodeCommand stores the argv as a JSON array. A markdown skill has none, stored as an empty array.
func encodeCommand(skill models.Skill) (string, error) {
	command := skill.Command()
	if command == nil {
		command = []string{}
	}
	encoded, err := json.Marshal(command)
	if err != nil {
		return "", storageError(fmt.Errorf("encode the command of skill %s: %w", skill.Name(), err))
	}
	return string(encoded), nil
}

// timeoutSeconds stores the timeout of a script skill in whole seconds; a markdown skill stores zero.
func timeoutSeconds(skill models.Skill) int64 {
	return int64(skill.Timeout() / time.Second)
}

// toSkill rebuilds a stored skill through the domain constructor, so a row that breaks an invariant is reported rather
// than returned.
func toSkill(row memorygen.Skill) (models.Skill, error) {
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return models.Skill{}, storageError(fmt.Errorf("stored skill %s: %w", row.Name, err))
	}
	var command []string
	if err := json.Unmarshal([]byte(row.Command), &command); err != nil {
		return models.Skill{}, storageError(fmt.Errorf("stored skill %s command: %w", row.Name, err))
	}
	skill, err := models.RestoreSkill(models.SkillSpec{
		Name: row.Name, Description: row.Description, Kind: models.SkillKind(row.Kind),
		Instructions: row.Instructions, Command: command, InputSchema: row.InputSchema,
		Timeout: time.Duration(row.TimeoutSeconds) * time.Second,
	}, updatedAt)
	if err != nil {
		// The domain error already matches ErrInvalidSkill: the row is corrupt, not the storage that failed to read it.
		return models.Skill{}, fmt.Errorf("stored skill %s: %w", row.Name, err)
	}
	return skill, nil
}

// GetStoredSkill returns the row as stored, without the domain checks. It fails with ErrSkillNotFound. Only a command that
// is not JSON is reported as a storage error: every other stored value is kept as it is.
func (s *memoryStore) GetStoredSkill(ctx context.Context, name string) (outbound.StoredSkill, error) {
	row, err := s.queries.GetSkill(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return outbound.StoredSkill{}, berrors.ErrSkillNotFound
	}
	if err != nil {
		return outbound.StoredSkill{}, storageError(err)
	}
	var command []string
	if err := json.Unmarshal([]byte(row.Command), &command); err != nil {
		return outbound.StoredSkill{}, storageError(fmt.Errorf("stored skill %s command: %w", row.Name, err))
	}
	return outbound.StoredSkill{
		Name: row.Name, Description: row.Description, Kind: row.Kind, Instructions: row.Instructions,
		Command: command, InputSchema: row.InputSchema, TimeoutSeconds: row.TimeoutSeconds, UpdatedAt: row.UpdatedAt,
	}, nil
}
