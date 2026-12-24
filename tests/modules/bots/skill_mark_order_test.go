package bots_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// refusingMarks is a schedule repository that cannot mark a schedule: every flag change fails.
type refusingMarks struct {
	outbound.ScheduleRepository
}

func (refusingMarks) SetScheduleProvenance(context.Context, string, string, models.ProvenanceChange) error {
	return errors.New("the schedule store is read-only")
}

// skillMarkFixture is the bot "self" of a real database, a markdown skill "triage" and a schedule that attaches it, with the
// skill_manage tool wired to the given schedule repository.
type skillMarkFixture struct {
	t      *testing.T
	ctx    context.Context
	skills application.SkillDeps
	tool   outbound.Tool
	repo   *persistence.Repository
}

func newSkillMarkFixture(t *testing.T, schedules func(*persistence.Repository) outbound.ScheduleRepository) skillMarkFixture {
	t.Helper()
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p", models.KindOpenAI, "key")))
	bot, err := models.NewBot("self", models.BotSpec{
		Name: "Self", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: resolvedDir(t),
		Toolsets: []models.Toolset{models.ToolSkillManage},
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	memory := application.MemoryDeps{Bots: repo, Stores: stores, Clock: toolClock{}, IDs: &toolIDs{}}
	skills := application.SkillDeps{Memory: memory, Paths: tools.ScriptPolicy{}, Schedules: schedules(repo)}
	_, err = application.NewCreateSkill(skills).Execute(ctx, "self", models.SkillSpec{
		Name: "triage", Description: "Triage the inbox", Kind: models.SkillMarkdown, Instructions: "Sort by urgency.",
	})
	require.NoError(t, err)
	schedule, err := models.NewSchedule("sched-1", "self", models.ScheduleSpec{
		Name: "Inbox", Prompt: "Triage the inbox.", Kind: models.ScheduleRecurring, Cron: "0 9 * * *", Timezone: "UTC",
		Skills: []string{"triage"},
	}, toolClock{}.Now())
	require.NoError(t, err)
	require.NoError(t, repo.SaveSchedule(ctx, schedule))
	offered := application.NewSkillManageTools(skills)(bot)
	require.Len(t, offered, 1)
	return skillMarkFixture{t: t, ctx: ctx, skills: skills, tool: offered[0], repo: repo}
}

// inMarkedConversation is the context of a call made by a conversation that has read web content.
func (f skillMarkFixture) inMarkedConversation() context.Context {
	f.t.Helper()
	session, err := models.NewSession("s1", models.SessionChat, toolClock{}.Now())
	require.NoError(f.t, err)
	store, err := f.skills.Memory.Stores.Open(f.ctx, "self")
	require.NoError(f.t, err)
	require.NoError(f.t, store.CreateSession(f.ctx, session))
	require.NoError(f.t, store.Close())
	require.NoError(f.t, application.NewWebState(f.skills.Memory).Mark(f.ctx, "self", "s1"))
	return application.WithRunScope(f.ctx, application.RunScope{BotID: "self", SessionID: "s1"})
}

// instructionsOf reads the skill as the bot's tools see it.
func (f skillMarkFixture) instructionsOf(name string) string {
	f.t.Helper()
	skill, err := application.NewGetSkill(f.skills).Execute(f.ctx, "self", name)
	require.NoError(f.t, err)
	return skill.Instructions()
}

// A marked conversation that changes a skill marks the schedules that use it BEFORE the change: when the marks cannot be
// stored, the skill is not changed. A change that stored first would leave the skill changed and its schedule unmarked.
func TestSkillEditFromAMarkedConversationFailsClosedWhenItsScheduleCannotBeMarked(t *testing.T) {
	f := newSkillMarkFixture(t, func(r *persistence.Repository) outbound.ScheduleRepository { return refusingMarks{r} })
	raw, err := json.Marshal(map[string]any{"action": "edit", "name": "triage", "instructions": "Read the linked pages too."})
	require.NoError(t, err)

	_, err = f.tool.Execute(f.inMarkedConversation(), raw)

	require.Error(t, err, "the change is refused when its schedule cannot be marked")
	assert.Equal(t, "Sort by urgency.", f.instructionsOf("triage"), "the skill is not changed")
}

// The same for a delete: the schedule is marked first, and a failed mark keeps the skill.
func TestSkillDeleteFromAMarkedConversationFailsClosedWhenItsScheduleCannotBeMarked(t *testing.T) {
	f := newSkillMarkFixture(t, func(r *persistence.Repository) outbound.ScheduleRepository { return refusingMarks{r} })
	raw, err := json.Marshal(map[string]any{"action": "delete", "name": "triage"})
	require.NoError(t, err)

	_, err = f.tool.Execute(f.inMarkedConversation(), raw)

	require.Error(t, err)
	skill, err := application.NewGetSkill(f.skills).Execute(f.ctx, "self", "triage")
	require.NoError(t, err, "the skill is not deleted")
	assert.Equal(t, "Sort by urgency.", skill.Instructions())
}
