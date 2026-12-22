package models

import (
	"fmt"
	"strings"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// ChangeEntity says which kind of thing a change touched.
type ChangeEntity string

const (
	// EntityMemory is a memory of the bot; its key is the memory id.
	EntityMemory ChangeEntity = "memory"
	// EntitySkill is a skill of the bot; its key is the skill name.
	EntitySkill ChangeEntity = "skill"
)

// ChangeAction says what a change did to its entity.
type ChangeAction string

const (
	// ActionCreate stored a new entity: the change has an after state and no before state.
	ActionCreate ChangeAction = "create"
	// ActionUpdate replaced an entity: the change has both states.
	ActionUpdate ChangeAction = "update"
	// ActionDelete removed an entity: the change has a before state and no after state.
	ActionDelete ChangeAction = "delete"
)

// ChangeActor says who made a change: the bot through its tools, or the user through the screens.
type ChangeActor string

const (
	// ActorBot is a change the bot made through its own tools.
	ActorBot ChangeActor = "bot"
	// ActorUser is a change the user made, or a revert the user asked for.
	ActorUser ChangeActor = "user"
)

// ChangeSpec is the data of a change. Before and After are the snapshots of the entity (JSON text, built by the use
// cases): Before is empty for a create, After is empty for a delete. Reverts names the change this one reverts, when it
// is a revert.
type ChangeSpec struct {
	ID      string
	Entity  ChangeEntity
	Key     string
	Action  ChangeAction
	Actor   ChangeActor
	Before  string
	After   string
	Reverts string
}

// Change is one entry of a bot's history: what changed, its before and after states, who changed it and when. A change
// is immutable, except for its revert mark: RevertedBy names the change that reverted it, and a change is reverted at
// most once.
type Change struct {
	id         string
	entity     ChangeEntity
	key        string
	action     ChangeAction
	actor      ChangeActor
	before     string
	after      string
	reverts    string
	revertedBy string
	at         time.Time
}

// NewChange validates a new change and stamps it with at. It is not reverted.
func NewChange(spec ChangeSpec, at time.Time) (Change, error) {
	if err := ValidateID(spec.ID); err != nil {
		return Change{}, invalidChange(err.Error())
	}
	if spec.Reverts != "" {
		if err := ValidateID(spec.Reverts); err != nil {
			return Change{}, invalidChange(err.Error())
		}
	}
	switch spec.Entity {
	case EntityMemory, EntitySkill:
	default:
		return Change{}, invalidChange(fmt.Sprintf("the entity %q must be memory or skill", spec.Entity))
	}
	switch spec.Actor {
	case ActorBot, ActorUser:
	default:
		return Change{}, invalidChange(fmt.Sprintf("the actor %q must be bot or user", spec.Actor))
	}
	if strings.TrimSpace(spec.Key) == "" {
		return Change{}, invalidChange("the key of the changed entity is required")
	}
	if err := checkStates(spec); err != nil {
		return Change{}, err
	}
	return Change{
		id: spec.ID, entity: spec.Entity, key: spec.Key, action: spec.Action, actor: spec.Actor,
		before: spec.Before, after: spec.After, reverts: spec.Reverts, at: at,
	}, nil
}

// RestoreChange rebuilds a stored change, validating it again, with its revert mark.
func RestoreChange(spec ChangeSpec, revertedBy string, at time.Time) (Change, error) {
	change, err := NewChange(spec, at)
	if err != nil {
		return Change{}, err
	}
	if revertedBy != "" {
		if err := ValidateID(revertedBy); err != nil {
			return Change{}, invalidChange(err.Error())
		}
	}
	change.revertedBy = revertedBy
	return change, nil
}

// checkStates enforces the shape of the states each action carries.
func checkStates(spec ChangeSpec) error {
	switch spec.Action {
	case ActionCreate:
		if spec.Before != "" || spec.After == "" {
			return invalidChange("a create has an after state and no before state")
		}
	case ActionUpdate:
		if spec.Before == "" || spec.After == "" {
			return invalidChange("an update has both a before and an after state")
		}
	case ActionDelete:
		if spec.Before == "" || spec.After != "" {
			return invalidChange("a delete has a before state and no after state")
		}
	default:
		return invalidChange(fmt.Sprintf("the action %q must be create, update or delete", spec.Action))
	}
	return nil
}

// MarkReverted returns the change marked as reverted by the given change. The receiver is not changed. A change that is
// already reverted fails with ErrChangeReverted.
func (c Change) MarkReverted(by string) (Change, error) {
	if c.Reverted() {
		return Change{}, fmt.Errorf("%w: change %s was reverted by %s", berrors.ErrChangeReverted, c.id, c.revertedBy)
	}
	if err := ValidateID(by); err != nil {
		return Change{}, invalidChange(err.Error())
	}
	c.revertedBy = by
	return c, nil
}

// ID is the identifier of the change within its bot.
func (c Change) ID() string { return c.id }

// Entity is the kind of thing the change touched.
func (c Change) Entity() ChangeEntity { return c.entity }

// Key is the memory id or the skill name the change touched.
func (c Change) Key() string { return c.key }

// Action is what the change did.
func (c Change) Action() ChangeAction { return c.action }

// Actor is who made the change.
func (c Change) Actor() ChangeActor { return c.actor }

// Before is the snapshot of the entity before the change; empty for a create.
func (c Change) Before() string { return c.before }

// After is the snapshot of the entity after the change; empty for a delete.
func (c Change) After() string { return c.after }

// Reverts is the id of the change this one reverts; empty when it is not a revert.
func (c Change) Reverts() string { return c.reverts }

// RevertedBy is the id of the change that reverted this one; empty while it stands.
func (c Change) RevertedBy() string { return c.revertedBy }

// Reverted reports whether a later change reverted this one.
func (c Change) Reverted() bool { return c.revertedBy != "" }

// At is when the change was made.
func (c Change) At() time.Time { return c.at }

func invalidChange(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidChange, reason)
}
