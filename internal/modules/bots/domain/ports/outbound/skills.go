package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// SkillStore keeps the skills of one bot. It lives in the bot's own file, so another bot never sees them.
type SkillStore interface {
	// CreateSkill stores a new skill. It fails with ErrSkillExists when the name is taken.
	CreateSkill(ctx context.Context, skill models.Skill) error
	// ReplaceSkill stores the new content of an existing skill. It fails with ErrSkillNotFound.
	ReplaceSkill(ctx context.Context, skill models.Skill) error
	// GetSkill fails with ErrSkillNotFound.
	GetSkill(ctx context.Context, name string) (models.Skill, error)
	// ListSkills returns the skills ordered by name.
	ListSkills(ctx context.Context) ([]models.Skill, error)
	// DeleteSkill removes a skill. It fails with ErrSkillNotFound.
	DeleteSkill(ctx context.Context, name string) error
}

// ScriptPaths judges the paths a script command names against the directory of its bot. The adapter that owns the file
// system implements it; the use cases only call it, so they never import the guard.
type ScriptPaths interface {
	// Check fails with ErrSkillPath when the command names a path outside root, directly or through a symbolic link. A
	// bare interpreter name is left to the skill's own validation.
	Check(root string, command []string) error
}
