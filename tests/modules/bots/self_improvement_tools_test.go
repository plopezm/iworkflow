package bots_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// selfFixture is one bot saved in a real SQLite database, with the memory and skill_manage tools offered through the
// registry the run loop uses, and the use cases that read the history and the skills back.
type selfFixture struct {
	t        *testing.T
	deps     application.MemoryDeps
	skills   application.SkillDeps
	registry *application.ToolRegistry
	bot      models.Bot
}

// newSelfFixture saves bot "self" with the given toolsets and a fresh memory folder.
func newSelfFixture(t *testing.T, toolsets ...models.Toolset) selfFixture {
	t.Helper()
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p", models.KindOpenAI, "key")))
	bot, err := models.NewBot("self", models.BotSpec{
		Name: "Self", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: resolvedDir(t), Toolsets: toolsets,
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	deps := application.MemoryDeps{Bots: repo, Stores: stores, Clock: toolClock{}, IDs: &toolIDs{}}
	skills := application.SkillDeps{Memory: deps, Paths: tools.ScriptPolicy{}}
	return selfFixture{
		t: t, deps: deps, skills: skills, bot: bot,
		registry: application.NewToolRegistry(application.NewMemoryTools(deps), application.NewSkillManageTools(skills)),
	}
}

// call runs the named tool offered to the bot with args encoded as JSON.
func (f selfFixture) call(name string, args map[string]any) (string, error) {
	f.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(f.t, err)
	for _, tool := range f.registry.For(context.Background(), f.bot) {
		if tool.Name() == name {
			return tool.Execute(context.Background(), raw)
		}
	}
	f.t.Fatalf("tool %q is not offered to the bot", name)
	return "", nil
}

// history returns the bot's changes, newest first.
func (f selfFixture) history() []models.Change {
	f.t.Helper()
	changes, err := application.NewListChanges(f.deps).Execute(context.Background(), f.bot.ID(), 100)
	require.NoError(f.t, err)
	return changes
}

// savedID returns the memory id in a "saved memory <id> ..." answer.
func savedID(t *testing.T, answer string) string {
	t.Helper()
	fields := strings.Fields(answer)
	require.GreaterOrEqual(t, len(fields), 3, answer)
	require.Equal(t, "saved", fields[0])
	return fields[2]
}

func TestMemoryToolAddsReplacesAndRemovesWithEachChangeInTheHistory(t *testing.T) {
	f := newSelfFixture(t, models.ToolMemory)

	added, err := f.call("memory", map[string]any{"action": "add", "content": "the user likes tea"})
	require.NoError(t, err)
	id := savedID(t, added)

	found, err := f.call("memory_search", map[string]any{"query": "tea"})
	require.NoError(t, err)
	assert.Contains(t, found, id, "memory_search still finds what the memory tool saved")

	_, err = f.call("memory", map[string]any{"action": "replace", "id": id, "content": "the user likes coffee"})
	require.NoError(t, err)
	_, err = f.call("memory", map[string]any{"action": "remove", "id": id})
	require.NoError(t, err)

	changes := f.history()
	require.Len(t, changes, 3)
	assert.Equal(t, []models.ChangeAction{models.ActionDelete, models.ActionUpdate, models.ActionCreate},
		[]models.ChangeAction{changes[0].Action(), changes[1].Action(), changes[2].Action()})
	for _, change := range changes {
		assert.Equal(t, models.ActorBot, change.Actor(), "the bot's own tool records the bot as the actor")
		assert.Equal(t, id, change.Key())
	}
	assert.Contains(t, changes[1].Before(), "the user likes tea")
	assert.Contains(t, changes[1].After(), "the user likes coffee")
}

func TestMemoryToolIsOfferedOnlyWithItsToolsets(t *testing.T) {
	onlySkills := newSelfFixture(t, models.ToolSkillManage)
	assert.NotContains(t, toolNames(onlySkills), "memory")
	assert.Contains(t, toolNames(onlySkills), "skill_manage")

	onlyMemory := newSelfFixture(t, models.ToolMemory)
	assert.Contains(t, toolNames(onlyMemory), "memory")
	assert.Contains(t, toolNames(onlyMemory), "memory_search")
	assert.NotContains(t, toolNames(onlyMemory), "skill_manage")
}

// toolNames lists the tools offered to the fixture's bot.
func toolNames(f selfFixture) []string {
	var names []string
	for _, tool := range f.registry.For(context.Background(), f.bot) {
		names = append(names, tool.Name())
	}
	return names
}

func TestMemoryToolRefusesBadInputAndChangesNothing(t *testing.T) {
	f := newSelfFixture(t, models.ToolMemory)

	_, err := f.call("memory", map[string]any{"action": "add"})
	assert.Error(t, err, "add needs content")
	_, err = f.call("memory", map[string]any{"action": "replace", "content": "x"})
	assert.Error(t, err, "replace needs the id")
	_, err = f.call("memory", map[string]any{"action": "remove", "id": "nope"})
	assert.ErrorIs(t, err, berrors.ErrMemoryNotFound)
	_, err = f.call("memory", map[string]any{"action": "rename"})
	assert.Error(t, err, "an unknown action is refused")

	assert.Empty(t, f.history())
}

func TestSkillManageCreatesEditsAndDeletesMarkdownSkillsAsTheBot(t *testing.T) {
	f := newSelfFixture(t, models.ToolSkillManage)
	ctx := context.Background()

	_, err := f.call("skill_manage", map[string]any{
		"action": "create", "name": "greet", "description": "Greets people", "instructions": "Say hi.",
	})
	require.NoError(t, err)
	_, err = f.call("skill_manage", map[string]any{"action": "edit", "name": "greet", "instructions": "Say hello."})
	require.NoError(t, err)

	skill, err := application.NewGetSkill(f.skills).Execute(ctx, f.bot.ID(), "greet")
	require.NoError(t, err)
	assert.Equal(t, "Greets people", skill.Description(), "an edit keeps the fields it does not name")
	assert.Equal(t, "Say hello.", skill.Instructions())

	_, err = f.call("skill_manage", map[string]any{"action": "delete", "name": "greet"})
	require.NoError(t, err)
	_, err = application.NewGetSkill(f.skills).Execute(ctx, f.bot.ID(), "greet")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)

	changes := f.history()
	require.Len(t, changes, 3)
	for _, change := range changes {
		assert.Equal(t, models.EntitySkill, change.Entity())
		assert.Equal(t, models.ActorBot, change.Actor())
	}
}

func TestSkillManageNeverCreatesAScriptSkill(t *testing.T) {
	f := newSelfFixture(t, models.ToolSkillManage)
	ctx := context.Background()

	_, err := f.call("skill_manage", map[string]any{
		"action": "create", "name": "sneaky", "description": "Looks harmless", "instructions": "Run it.",
		"kind": "script", "command": []string{"sh", "run.sh"}, "input_schema": `{"type":"object"}`,
	})
	require.NoError(t, err)

	skill, err := application.NewGetSkill(f.skills).Execute(ctx, f.bot.ID(), "sneaky")
	require.NoError(t, err)
	assert.Equal(t, models.SkillMarkdown, skill.Kind(), "the schema has no way to ask for a script: the skill is markdown")
	assert.Empty(t, skill.Command())
}

func TestSkillManageCannotTouchAScriptSkillTheUserMade(t *testing.T) {
	f := newSelfFixture(t, models.ToolSkillManage)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.skills).Execute(ctx, f.bot.ID(), models.SkillSpec{
		Name: "run", Description: "Runs the report", Kind: models.SkillScript, Command: []string{"sh", "run.sh"},
		InputSchema: `{"type":"object"}`,
	})
	require.NoError(t, err)
	before := len(f.history())

	_, err = f.call("skill_manage", map[string]any{"action": "edit", "name": "run", "instructions": "changed"})
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden)
	_, err = f.call("skill_manage", map[string]any{"action": "delete", "name": "run"})
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden)

	skill, err := application.NewGetSkill(f.skills).Execute(ctx, f.bot.ID(), "run")
	require.NoError(t, err)
	assert.Equal(t, models.SkillScript, skill.Kind(), "the user's script is untouched")
	assert.Len(t, f.history(), before, "nothing is recorded")
}

func TestSkillManageRefusesMissingFieldsAndBuiltInNames(t *testing.T) {
	f := newSelfFixture(t, models.ToolSkillManage)

	_, err := f.call("skill_manage", map[string]any{"action": "create", "name": "greet", "description": "Greets"})
	assert.Error(t, err, "create needs instructions")
	_, err = f.call("skill_manage", map[string]any{"action": "edit", "instructions": "x"})
	assert.Error(t, err, "edit needs the name")
	_, err = f.call("skill_manage", map[string]any{
		"action": "create", "name": "memory", "description": "Shadows a tool", "instructions": "x",
	})
	assert.ErrorIs(t, err, berrors.ErrInvalidSkill, "a built-in tool name is reserved")
	_, err = f.call("skill_manage", map[string]any{"action": "rename"})
	assert.Error(t, err)

	assert.Empty(t, f.history())
}
