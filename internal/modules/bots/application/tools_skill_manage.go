package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const skillManageSchema = `{"type":"object","properties":{` +
	`"action":{"type":"string","enum":["create","edit","delete"],"description":"create stores a new markdown skill; edit changes the description or the instructions of one; delete removes one."},` +
	`"name":{"type":"string","description":"The skill name: lower case letters, digits, '_' and '-', starting with a letter or a digit."},` +
	`"description":{"type":"string","description":"One line on what the skill is for (create; edit when it changes)."},` +
	`"instructions":{"type":"string","description":"The markdown instructions the skill gives you (create; edit when they change)."}},` +
	`"required":["action","name"]}`

// skillManageUses are the use cases behind skill_manage, already bound to the bot as their actor.
type skillManageUses struct {
	read      *ReadStoredSkill
	create    *CreateSkill
	update    *UpdateSkill
	remove    *DeleteSkill
	deps      MemoryDeps
	schedules outbound.ScheduleRepository
}

// NewSkillManageTools offers skill_manage, which creates, edits and deletes the bot's own markdown skills. The tool always
// records the bot as the actor, and it never makes a script skill: scripts run commands, and only the user grants them.
// A script skill is refused for the bot whatever the input says.
func NewSkillManageTools(deps SkillDeps) ToolProviderFunc {
	botDeps := deps.By(models.ActorBot)
	uses := skillManageUses{
		read: NewReadStoredSkill(botDeps), create: NewCreateSkill(botDeps), update: NewUpdateSkill(botDeps),
		remove: NewDeleteSkill(botDeps), deps: botDeps.Memory, schedules: deps.Schedules,
	}
	return func(bot models.Bot) []outbound.Tool {
		id := bot.ID()
		return []outbound.Tool{
			&funcTool{
				name: "skill_manage",
				description: "Create, edit or delete a markdown skill of yours: a reusable procedure you load later with " +
					"skills_list and skill_view. Do it yourself, without asking: every change is recorded and the user can revert it.",
				toolset: models.ToolSkillManage,
				schema:  json.RawMessage(skillManageSchema),
				run: func(ctx context.Context, args json.RawMessage) (string, error) {
					return uses.run(ctx, id, args)
				},
			},
		}
	}
}

// run performs one action. The model's input is read into a fixed shape, so any field the schema does not name, such as a
// kind or a command, is ignored: the skill it makes is always markdown.
//
// A change made from a conversation that has read web content marks every schedule that attaches the skill, and the marks are
// stored BEFORE the skill changes: when they cannot be stored, the skill is not changed (fail closed). A schedule attached
// to a skill that a marked conversation creates, edits or deletes therefore never runs unmarked.
func (u skillManageUses) run(ctx context.Context, botID string, args json.RawMessage) (string, error) {
	var in struct {
		Action       string `json:"action"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		Instructions string `json:"instructions"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return "", err
	}
	marked, err := u.conversationMarked(ctx, botID)
	if err != nil {
		return "", err
	}
	if marked && validSkillAction(in.Action) {
		if u.schedules == nil {
			return "", errors.New("skill_manage cannot mark the schedules of the conversation: no schedule store is configured")
		}
		if err := u.markSchedulesUsing(ctx, botID, in.Name); err != nil {
			return "", fmt.Errorf("the skill is not changed, because its schedules could not be marked: %w", err)
		}
	}
	_, text, err := u.change(ctx, botID, in.Action, in.Name, in.Description, in.Instructions)
	if err != nil {
		return "", err
	}
	return text, nil
}

// validSkillAction reports whether the action is one that changes a skill.
func validSkillAction(action string) bool {
	return action == "create" || action == "edit" || action == "delete"
}

// change performs the action on the skill and returns the name of the skill and the answer for the model.
func (u skillManageUses) change(ctx context.Context, botID string, action string, skillName string, description string, instructions string) (string, string, error) {
	switch action {
	case "create":
		skill, err := u.create.Execute(ctx, botID, models.SkillSpec{
			Name: skillName, Description: description, Kind: models.SkillMarkdown, Instructions: instructions,
		})
		if err != nil {
			return "", "", err
		}
		return skill.Name(), "created skill " + skill.Name(), nil
	case "edit":
		// The row is read as stored, so a legacy row that no longer validates can be repaired by naming valid values.
		current, err := u.read.Execute(ctx, botID, skillName)
		if err != nil {
			return "", "", err
		}
		if err := refuseScriptChange(u.deps, models.SkillKind(current.Kind)); err != nil {
			return "", "", err
		}
		spec := models.SkillSpec{
			Name: current.Name, Description: current.Description, Kind: models.SkillKind(current.Kind), Instructions: current.Instructions,
		}
		if strings.TrimSpace(description) != "" {
			spec.Description = description
		}
		if strings.TrimSpace(instructions) != "" {
			spec.Instructions = instructions
		}
		if _, err := u.update.Execute(ctx, botID, spec); err != nil {
			return "", "", err
		}
		return current.Name, "updated skill " + current.Name, nil
	case "delete":
		if err := u.remove.Execute(ctx, botID, skillName); err != nil {
			return "", "", err
		}
		return skillName, "deleted skill " + skillName, nil
	}
	return "", "", fmt.Errorf("%w: the action %q must be create, edit or delete", berrors.ErrInvalidSkill, action)
}

// conversationMarked reports whether the conversation the call runs in has read web content. A call outside a conversation
// has no mark.
func (u skillManageUses) conversationMarked(ctx context.Context, botID string) (bool, error) {
	scope, ok := RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return false, nil
	}
	marked, err := NewWebState(u.deps).Marked(ctx, botID, scope.SessionID)
	if err != nil {
		return false, fmt.Errorf("the conversation cannot be checked, so the skill is not changed: %w", err)
	}
	return marked, nil
}

// markSchedulesUsing marks every schedule of the bot that attaches the skill. The mark only ever sets the flag.
func (u skillManageUses) markSchedulesUsing(ctx context.Context, botID string, skill string) error {
	schedules, err := u.schedules.ListSchedules(ctx, botID)
	if err != nil {
		return fmt.Errorf("list schedules: %w", err)
	}
	for _, schedule := range schedules {
		if !slices.Contains(schedule.Skills(), skill) {
			continue
		}
		if err := u.schedules.SetScheduleProvenance(ctx, botID, schedule.ID(), models.ProvenanceChange{InheritsMark: true}); err != nil {
			return fmt.Errorf("mark schedule %s: %w", schedule.ID(), err)
		}
	}
	return nil
}
