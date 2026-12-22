package application

import (
	"context"
	"encoding/json"
	"fmt"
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
	read   *ReadStoredSkill
	create *CreateSkill
	update *UpdateSkill
	remove *DeleteSkill
	deps   MemoryDeps
}

// NewSkillManageTools offers skill_manage, which creates, edits and deletes the bot's own markdown skills. The tool always
// records the bot as the actor, and it never makes a script skill: scripts run commands, and only the user grants them.
// A script skill is refused for the bot whatever the input says.
func NewSkillManageTools(deps SkillDeps) ToolProviderFunc {
	botDeps := deps.By(models.ActorBot)
	uses := skillManageUses{
		read: NewReadStoredSkill(botDeps), create: NewCreateSkill(botDeps), update: NewUpdateSkill(botDeps),
		remove: NewDeleteSkill(botDeps), deps: botDeps.Memory,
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
	switch in.Action {
	case "create":
		skill, err := u.create.Execute(ctx, botID, models.SkillSpec{
			Name: in.Name, Description: in.Description, Kind: models.SkillMarkdown, Instructions: in.Instructions,
		})
		if err != nil {
			return "", err
		}
		return "created skill " + skill.Name(), nil
	case "edit":
		// The row is read as stored, so a legacy row that no longer validates can be repaired by naming valid values.
		current, err := u.read.Execute(ctx, botID, in.Name)
		if err != nil {
			return "", err
		}
		if err := refuseScriptChange(u.deps, models.SkillKind(current.Kind)); err != nil {
			return "", err
		}
		spec := models.SkillSpec{
			Name: current.Name, Description: current.Description, Kind: models.SkillKind(current.Kind), Instructions: current.Instructions,
		}
		if strings.TrimSpace(in.Description) != "" {
			spec.Description = in.Description
		}
		if strings.TrimSpace(in.Instructions) != "" {
			spec.Instructions = in.Instructions
		}
		if _, err := u.update.Execute(ctx, botID, spec); err != nil {
			return "", err
		}
		return "updated skill " + current.Name, nil
	case "delete":
		if err := u.remove.Execute(ctx, botID, in.Name); err != nil {
			return "", err
		}
		return "deleted skill " + in.Name, nil
	}
	return "", fmt.Errorf("%w: the action %q must be create, edit or delete", berrors.ErrInvalidSkill, in.Action)
}
