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

// ListSkills returns the skills ordered by name.
func (s *memoryStore) ListSkills(ctx context.Context) ([]models.Skill, error) {
	rows, err := s.queries.ListSkills(ctx)
	if err != nil {
		return nil, storageError(err)
	}
	skills := make([]models.Skill, 0, len(rows))
	for _, row := range rows {
		skill, err := toSkill(row)
		if err != nil {
			return nil, err
		}
		skills = append(skills, skill)
	}
	return skills, nil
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
		return models.Skill{}, fmt.Errorf("%w: stored skill %s: %w", berrors.ErrMemoryStorage, row.Name, err)
	}
	return skill, nil
}
