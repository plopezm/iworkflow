package application

import (
	"context"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// SkillDeps are the collaborators of the skill use cases.
type SkillDeps struct {
	// Memory gives the bots, their per-bot files and the clock that stamps the skills.
	Memory MemoryDeps
	// Paths judges the paths of a script command against the bot's directory.
	Paths outbound.ScriptPaths
	// Schedules marks the schedules that run a skill a marked conversation changes.
	Schedules outbound.ScheduleRepository
}

// By returns the deps for the changes of an actor (see MemoryDeps.By).
func (d SkillDeps) By(actor models.ChangeActor) SkillDeps {
	d.Memory = d.Memory.By(actor)
	return d
}

// refuseScriptChange refuses a change of a script skill made by the bot. A script runs commands, so the user, who grants
// it, creates and changes the scripts; the bot may only work on markdown skills.
func refuseScriptChange(deps MemoryDeps, kind models.SkillKind) error {
	if deps.actor() == models.ActorBot && kind == models.SkillScript {
		return fmt.Errorf("%w: script skills are created and changed by the user", berrors.ErrScriptSkillForbidden)
	}
	return nil
}

// checkSkillPaths judges the command of a script skill against the directory of the bot. A markdown skill names no path.
// A missing policy refuses the script: nothing is stored on a guess.
func checkSkillPaths(paths outbound.ScriptPaths, bot models.Bot, skill models.Skill) error {
	if skill.Kind() != models.SkillScript {
		return nil
	}
	if paths == nil {
		return fmt.Errorf("%w: no script path policy is configured", berrors.ErrSkillPath)
	}
	if err := paths.Check(bot.Workdir(), skill.Command()); err != nil {
		return fmt.Errorf("check script path: %w", err)
	}
	return nil
}

// CreateSkill stores a new skill of a bot. The spec is validated before the bot's file is opened, so an invalid skill
// changes nothing. A script skill is refused when its command names a path outside the bot's directory.
type CreateSkill struct{ deps SkillDeps }

// NewCreateSkill builds the use case.
func NewCreateSkill(deps SkillDeps) *CreateSkill { return &CreateSkill{deps: deps} }

// Execute fails with ErrInvalidSkill, ErrBotNotFound, ErrSkillPath, ErrSkillExists, ErrScriptSkillForbidden (the bot
// creating a script) or ErrMemoryStorage. The skill and its change in the history are stored in one transaction.
func (u *CreateSkill) Execute(ctx context.Context, botID string, spec models.SkillSpec) (skill models.Skill, err error) {
	skill, err = models.NewSkill(spec, u.deps.Memory.Clock.Now())
	if err != nil {
		return models.Skill{}, fmt.Errorf("create skill: %w", err)
	}
	if err = refuseScriptChange(u.deps.Memory, skill.Kind()); err != nil {
		return models.Skill{}, fmt.Errorf("create skill: %w", err)
	}
	bot, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return models.Skill{}, fmt.Errorf("create skill: %w", err)
	}
	defer closeStore(store, &err)
	if err = checkSkillPaths(u.deps.Paths, bot, skill); err != nil {
		return models.Skill{}, fmt.Errorf("create skill: %w", err)
	}
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		if err := tx.CreateSkill(ctx, skill); err != nil {
			return fmt.Errorf("create skill: %w", err)
		}
		row, err := tx.GetStoredSkill(ctx, skill.Name())
		if err != nil {
			return fmt.Errorf("read skill: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps.Memory, models.ChangeSpec{
			Entity: models.EntitySkill, Key: skill.Name(), Action: models.ActionCreate, After: snapshotSkill(row),
		})
		return err
	})
	if err != nil {
		return models.Skill{}, fmt.Errorf("create skill: %w", err)
	}
	return skill, nil
}

// UpdateSkill replaces a skill of a bot, found by the name in the spec, and restamps it. The same checks as CreateSkill
// apply; the stored skill is untouched when any of them fails.
type UpdateSkill struct{ deps SkillDeps }

// NewUpdateSkill builds the use case.
func NewUpdateSkill(deps SkillDeps) *UpdateSkill { return &UpdateSkill{deps: deps} }

// Execute fails with ErrInvalidSkill, ErrBotNotFound, ErrSkillPath, ErrSkillNotFound, ErrScriptSkillForbidden (the bot
// touching a script) or ErrMemoryStorage. The new content and its change in the history are stored in one transaction.
func (u *UpdateSkill) Execute(ctx context.Context, botID string, spec models.SkillSpec) (skill models.Skill, err error) {
	skill, err = models.ReviseSkill(spec, u.deps.Memory.Clock.Now())
	if err != nil {
		return models.Skill{}, fmt.Errorf("update skill: %w", err)
	}
	if err = refuseScriptChange(u.deps.Memory, skill.Kind()); err != nil {
		return models.Skill{}, fmt.Errorf("update skill: %w", err)
	}
	bot, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return models.Skill{}, fmt.Errorf("update skill: %w", err)
	}
	defer closeStore(store, &err)
	if err = checkSkillPaths(u.deps.Paths, bot, skill); err != nil {
		return models.Skill{}, fmt.Errorf("update skill: %w", err)
	}
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		before, err := tx.GetStoredSkill(ctx, skill.Name())
		if err != nil {
			return fmt.Errorf("read skill: %w", err)
		}
		if err := refuseScriptChange(u.deps.Memory, models.SkillKind(before.Kind)); err != nil {
			return err
		}
		if err := tx.ReplaceSkill(ctx, skill); err != nil {
			return fmt.Errorf("replace skill: %w", err)
		}
		after, err := tx.GetStoredSkill(ctx, skill.Name())
		if err != nil {
			return fmt.Errorf("read skill: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps.Memory, models.ChangeSpec{
			Entity: models.EntitySkill, Key: skill.Name(), Action: models.ActionUpdate,
			Before: snapshotSkill(before), After: snapshotSkill(after),
		})
		return err
	})
	if err != nil {
		return models.Skill{}, fmt.Errorf("update skill: %w", err)
	}
	return skill, nil
}

// DeleteSkill removes a skill of a bot.
type DeleteSkill struct{ deps SkillDeps }

// NewDeleteSkill builds the use case.
func NewDeleteSkill(deps SkillDeps) *DeleteSkill { return &DeleteSkill{deps: deps} }

// Execute fails with ErrBotNotFound, ErrSkillNotFound, ErrScriptSkillForbidden (the bot deleting a script) or
// ErrMemoryStorage. The deletion and its change in the history are stored in one transaction.
func (u *DeleteSkill) Execute(ctx context.Context, botID string, name string) (err error) {
	_, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return fmt.Errorf("delete skill: %w", err)
	}
	defer closeStore(store, &err)
	err = store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		before, err := tx.GetStoredSkill(ctx, name)
		if err != nil {
			return fmt.Errorf("read skill: %w", err)
		}
		if err := refuseScriptChange(u.deps.Memory, models.SkillKind(before.Kind)); err != nil {
			return err
		}
		if err := tx.DeleteSkill(ctx, name); err != nil {
			return fmt.Errorf("delete skill: %w", err)
		}
		_, err = recordChange(ctx, tx, u.deps.Memory, models.ChangeSpec{
			Entity: models.EntitySkill, Key: name, Action: models.ActionDelete, Before: snapshotSkill(before),
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("delete skill: %w", err)
	}
	return nil
}

// ListSkills returns the skills of a bot ordered by name, and the names of its stored rows that no longer validate.
type ListSkills struct{ deps SkillDeps }

// NewListSkills builds the use case.
func NewListSkills(deps SkillDeps) *ListSkills { return &ListSkills{deps: deps} }

// Execute fails with ErrBotNotFound or ErrMemoryStorage. A stored row that no longer validates is not an error: it is left
// out of the skills and its name is returned in unavailable.
func (u *ListSkills) Execute(ctx context.Context, botID string) (skills []models.Skill, unavailable []string, err error) {
	_, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return nil, nil, fmt.Errorf("list skills: %w", err)
	}
	defer closeStore(store, &err)
	skills, unavailable, err = store.ListSkills(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list skills: %w", err)
	}
	return skills, unavailable, nil
}

// GetSkill returns one skill of a bot.
type GetSkill struct{ deps SkillDeps }

// NewGetSkill builds the use case.
func NewGetSkill(deps SkillDeps) *GetSkill { return &GetSkill{deps: deps} }

// Execute fails with ErrBotNotFound, ErrSkillNotFound or ErrMemoryStorage.
func (u *GetSkill) Execute(ctx context.Context, botID string, name string) (skill models.Skill, err error) {
	_, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return models.Skill{}, fmt.Errorf("get skill: %w", err)
	}
	defer closeStore(store, &err)
	skill, err = store.GetSkill(ctx, name)
	if err != nil {
		return models.Skill{}, fmt.Errorf("get skill: %w", err)
	}
	return skill, nil
}

// ReadStoredSkill returns the row of a skill as the file holds it, without the domain checks: the values a repair starts
// from, which may not validate. ListSkills and GetSkill keep answering only for valid rows.
type ReadStoredSkill struct{ deps SkillDeps }

// NewReadStoredSkill builds the use case.
func NewReadStoredSkill(deps SkillDeps) *ReadStoredSkill { return &ReadStoredSkill{deps: deps} }

// Execute fails with ErrBotNotFound, ErrSkillNotFound or ErrMemoryStorage.
func (u *ReadStoredSkill) Execute(ctx context.Context, botID string, name string) (row outbound.StoredSkill, err error) {
	_, store, err := openBotMemory(ctx, u.deps.Memory, botID)
	if err != nil {
		return outbound.StoredSkill{}, fmt.Errorf("read skill: %w", err)
	}
	defer closeStore(store, &err)
	row, err = store.GetStoredSkill(ctx, name)
	if err != nil {
		return outbound.StoredSkill{}, fmt.Errorf("read skill: %w", err)
	}
	return row, nil
}
