package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// listChanges returns the bot's history, newest first.
func listChanges(t *testing.T, deps application.MemoryDeps, botID string) []models.Change {
	t.Helper()
	changes, err := application.NewListChanges(deps).Execute(context.Background(), botID, 100)
	require.NoError(t, err)
	return changes
}

// changeByID returns the change of the history with the given id.
func changeByID(t *testing.T, changes []models.Change, id string) models.Change {
	t.Helper()
	for _, change := range changes {
		if change.ID() == id {
			return change
		}
	}
	t.Fatalf("no change %s in the history", id)
	return models.Change{}
}

// saveAs stores a memory of bot "lex" through the use case of the given actor and returns its id.
func saveAs(t *testing.T, f memFixture, deps application.MemoryDeps, content string) string {
	t.Helper()
	write, err := application.NewSaveMemory(deps).Execute(context.Background(), "lex", content)
	require.NoError(t, err)
	return write.Memory.ID()
}

func TestSaveMemoryRecordsACreateWithItsActor(t *testing.T) {
	f := newMemFixture(t, 12)
	id := saveAs(t, f, f.deps, "the user likes tea")

	changes := listChanges(t, f.deps, "lex")
	require.Len(t, changes, 1)
	assert.Equal(t, models.EntityMemory, changes[0].Entity())
	assert.Equal(t, id, changes[0].Key())
	assert.Equal(t, models.ActionCreate, changes[0].Action())
	assert.Equal(t, models.ActorUser, changes[0].Actor(), "deps without an actor record the user")
	assert.Empty(t, changes[0].Before())
	assert.Contains(t, changes[0].After(), "the user likes tea")

	botDeps := f.deps.By(models.ActorBot)
	saveAs(t, f, botDeps, "the bot saw a bug")
	changes = listChanges(t, f.deps, "lex")
	assert.Equal(t, models.ActorBot, changes[0].Actor(), "deps of the bot record the bot")
}

func TestUpdateAndDeleteMemoryRecordTheirBeforeAndAfterStates(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "the user likes tea")

	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, "lex", id, "the user likes coffee")
	require.NoError(t, err)
	changes := listChanges(t, f.deps, "lex")
	require.Len(t, changes, 2)
	update := changes[0]
	assert.Equal(t, models.ActionUpdate, update.Action())
	assert.Contains(t, update.Before(), "the user likes tea")
	assert.Contains(t, update.After(), "the user likes coffee")

	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, "lex", id))
	changes = listChanges(t, f.deps, "lex")
	require.Len(t, changes, 3)
	deleted := changes[0]
	assert.Equal(t, models.ActionDelete, deleted.Action())
	assert.Contains(t, deleted.Before(), "the user likes coffee", "a delete keeps the last state")
	assert.Empty(t, deleted.After())
}

func TestFailedRecordLeavesTheMemoryAndTheHistoryUnchanged(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "the user likes tea")
	f.stores.stores["lex"].failRecord = errDisk

	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, "lex", id, "the user likes coffee")
	require.Error(t, err)
	assert.ErrorIs(t, err, errDisk)

	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, "the user likes tea", memories[0].Content(), "the write is undone with its record")
	assert.Len(t, listChanges(t, f.deps, "lex"), 1)
}

func TestListChangesIsNewestFirstScopedToTheBot(t *testing.T) {
	f := newMemFixture(t, 12)
	saveAs(t, f, f.deps, "first")
	saveAs(t, f, f.deps, "second")
	_, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "vec", "elsewhere")
	require.NoError(t, err)

	lex := listChanges(t, f.deps, "lex")
	require.Len(t, lex, 2, "the other bot's change is not listed")
	assert.Contains(t, lex[0].After(), "second")

	limited, err := application.NewListChanges(f.deps).Execute(context.Background(), "lex", 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
	assert.Contains(t, limited[0].After(), "second")

	_, err = application.NewListChanges(f.deps).Execute(context.Background(), "nobody", 10)
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
}

func TestRevertCreateDeletesTheMemoryAndRecordsTheRevert(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	saveAs(t, f, f.deps, "the user likes tea")
	created := listChanges(t, f.deps, "lex")[0]

	revert, err := application.NewRevertChange(f.deps).Execute(ctx, "lex", created.ID())
	require.NoError(t, err)
	assert.Equal(t, models.ActionDelete, revert.Action(), "reverting a create deletes")
	assert.Equal(t, created.ID(), revert.Reverts())
	assert.Equal(t, models.ActorUser, revert.Actor())

	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	assert.Empty(t, memories)
	changes := listChanges(t, f.deps, "lex")
	require.Len(t, changes, 2, "the revert is itself a change")
	assert.Equal(t, revert.ID(), changeByID(t, changes, created.ID()).RevertedBy(), "the reverted change is marked")
}

func TestRevertUpdateRestoresThePreviousContent(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "the user likes tea")
	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, "lex", id, "the user likes coffee")
	require.NoError(t, err)
	update := listChanges(t, f.deps, "lex")[0]

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", update.ID())
	require.NoError(t, err)

	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, "the user likes tea", memories[0].Content())
}

func TestRevertDeleteRestoresTheMemoryUnderItsIDAndIndexesIt(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "remember this fact")
	original, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, "lex", id))
	deleted := listChanges(t, f.deps, "lex")[0]

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", deleted.ID())
	require.NoError(t, err)

	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, id, memories[0].ID(), "the memory comes back with its id")
	assert.Equal(t, original[0].Content(), memories[0].Content())
	assert.True(t, original[0].CreatedAt().Equal(memories[0].CreatedAt()), "its creation time is kept")

	found, err := application.NewSearchMemory(f.deps).Execute(ctx, "lex", "remember", 5)
	require.NoError(t, err)
	require.Len(t, found.Hits, 1, "the restored memory is searchable again")
}

func TestRevertRefusesWhenALaterChangeTouchedTheEntity(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "the user likes tea")
	_, err := application.NewUpdateMemory(f.deps).Execute(ctx, "lex", id, "the user likes coffee")
	require.NoError(t, err)
	changes := listChanges(t, f.deps, "lex")
	create, later := changes[1], changes[0]

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", create.ID())
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrRevertConflict)
	assert.Contains(t, err.Error(), later.ID(), "the error names the later change to revert first")

	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, memories, 1)
	assert.Equal(t, "the user likes coffee", memories[0].Content(), "the later work is not destroyed")
	assert.Len(t, listChanges(t, f.deps, "lex"), 2, "no revert is recorded")
	assert.False(t, changeByID(t, listChanges(t, f.deps, "lex"), create.ID()).Reverted())
}

func TestRevertDeleteRefusesWhenTheIDIsTakenAgain(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	id := saveAs(t, f, f.deps, "remember this fact")
	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, "lex", id))
	deleted := listChanges(t, f.deps, "lex")[0]
	other, err := models.NewMemory(id, "a different fact", memNow)
	require.NoError(t, err)
	f.stores.stores["lex"].memories[id] = other

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", deleted.ID())
	assert.ErrorIs(t, err, berrors.ErrRevertConflict)
	assert.Equal(t, "a different fact", f.stores.stores["lex"].memories[id].Content(), "the memory on file is kept")
}

func TestRevertOfAChangeAlreadyRevertedIsRefused(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	saveAs(t, f, f.deps, "the user likes tea")
	created := listChanges(t, f.deps, "lex")[0]
	_, err := application.NewRevertChange(f.deps).Execute(ctx, "lex", created.ID())
	require.NoError(t, err)
	before := len(listChanges(t, f.deps, "lex"))

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", created.ID())
	assert.ErrorIs(t, err, berrors.ErrChangeReverted, "a change is reverted at most once")
	assert.Len(t, listChanges(t, f.deps, "lex"), before, "nothing is recorded")
}

func TestRevertOfARevertCanBeReverted(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()
	saveAs(t, f, f.deps, "the user likes tea")
	created := listChanges(t, f.deps, "lex")[0]
	revert, err := application.NewRevertChange(f.deps).Execute(ctx, "lex", created.ID())
	require.NoError(t, err)

	_, err = application.NewRevertChange(f.deps).Execute(ctx, "lex", revert.ID())
	require.NoError(t, err)
	memories, err := application.NewListMemories(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, memories, 1, "reverting the revert brings the memory back")
}

func TestRevertUnknownChangeFailsAndChangesNothing(t *testing.T) {
	f := newMemFixture(t, 12)
	saveAs(t, f, f.deps, "the user likes tea")

	_, err := application.NewRevertChange(f.deps).Execute(context.Background(), "lex", "missing")
	assert.ErrorIs(t, err, berrors.ErrChangeNotFound)
	assert.Len(t, listChanges(t, f.deps, "lex"), 1)
}

func TestRevertKeepsTheBotAsTheActorOfItsOwnChange(t *testing.T) {
	f := newMemFixture(t, 12)
	saveAs(t, f, f.deps.By(models.ActorBot), "the bot saw a bug")
	created := listChanges(t, f.deps, "lex")[0]

	revert, err := application.NewRevertChange(f.deps).Execute(context.Background(), "lex", created.ID())
	require.NoError(t, err)
	assert.Equal(t, models.ActorUser, revert.Actor(), "a revert is the user's action, whatever the actor it undoes")
}

func TestBotCannotCreateAScriptSkillAndNothingIsStored(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	botDeps := application.SkillDeps{Memory: f.mem.deps.By(models.ActorBot), Paths: f.paths}

	_, err := application.NewCreateSkill(botDeps).Execute(ctx, "lex", scriptInput("run", "sh", "run.sh"))
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden)

	skills, _, err := application.NewListSkills(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	assert.Empty(t, skills, "the refused script is not stored")
	assert.Empty(t, listChanges(t, f.deps.Memory, "lex"))
}

func TestUserCanStillCreateAScriptSkillAndItIsRecorded(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()

	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("run", "sh", "run.sh"))
	require.NoError(t, err)
	changes := listChanges(t, f.deps.Memory, "lex")
	require.Len(t, changes, 1)
	assert.Equal(t, models.EntitySkill, changes[0].Entity())
	assert.Equal(t, "run", changes[0].Key())
	assert.Equal(t, models.ActorUser, changes[0].Actor())
}

func TestBotCannotChangeOrDeleteAScriptSkill(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("run", "sh", "run.sh"))
	require.NoError(t, err)
	botDeps := application.SkillDeps{Memory: f.mem.deps.By(models.ActorBot), Paths: f.paths}

	_, err = application.NewUpdateSkill(botDeps).Execute(ctx, "lex", scriptInput("run", "bash", "other.sh"))
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden)
	_, err = application.NewUpdateSkill(botDeps).Execute(ctx, "lex", markdownInput("run"))
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden, "a script cannot be turned into markdown by the bot either")
	err = application.NewDeleteSkill(botDeps).Execute(ctx, "lex", "run")
	assert.ErrorIs(t, err, berrors.ErrScriptSkillForbidden)

	skill, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "run")
	require.NoError(t, err)
	assert.Equal(t, models.SkillScript, skill.Kind(), "the script is untouched")
	assert.Equal(t, []string{"sh", "run.sh"}, skill.Command())
}

func TestBotMarkdownSkillLifecycleIsRecordedAsTheBot(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	botDeps := application.SkillDeps{Memory: f.mem.deps.By(models.ActorBot), Paths: f.paths}

	_, err := application.NewCreateSkill(botDeps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)
	updated := markdownInput("greet")
	updated.Instructions = "Say hello."
	_, err = application.NewUpdateSkill(botDeps).Execute(ctx, "lex", updated)
	require.NoError(t, err)
	require.NoError(t, application.NewDeleteSkill(botDeps).Execute(ctx, "lex", "greet"))

	changes := listChanges(t, f.deps.Memory, "lex")
	require.Len(t, changes, 3)
	assert.Equal(t, models.ActionDelete, changes[0].Action())
	assert.Equal(t, models.ActionUpdate, changes[1].Action())
	assert.Contains(t, changes[1].Before(), "Say hi.")
	assert.Contains(t, changes[1].After(), "Say hello.")
	for _, change := range changes {
		assert.Equal(t, models.ActorBot, change.Actor())
	}
}

func TestRevertSkillUpdateRestoresTheInstructions(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	require.NoError(t, createMarkdownSkill(f, "greet"))
	updated := markdownInput("greet")
	updated.Instructions = "Say hello."
	_, err := application.NewUpdateSkill(f.deps).Execute(ctx, "lex", updated)
	require.NoError(t, err)
	update := listChanges(t, f.deps.Memory, "lex")[0]

	_, err = application.NewRevertChange(f.deps.Memory).Execute(ctx, "lex", update.ID())
	require.NoError(t, err)
	skill, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, "Say hi.", skill.Instructions())
}

func TestRevertSkillDeleteRestoresTheScriptForTheUser(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("run", "sh", "run.sh"))
	require.NoError(t, err)
	require.NoError(t, application.NewDeleteSkill(f.deps).Execute(ctx, "lex", "run"))
	deleted := listChanges(t, f.deps.Memory, "lex")[0]

	_, err = application.NewRevertChange(f.deps.Memory).Execute(ctx, "lex", deleted.ID())
	require.NoError(t, err)
	skill, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "run")
	require.NoError(t, err)
	assert.Equal(t, models.SkillScript, skill.Kind())
}

func TestRevertSkillRefusesWhenALaterChangeTouchedIt(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	require.NoError(t, createMarkdownSkill(f, "greet"))
	create := listChanges(t, f.deps.Memory, "lex")[0]
	updated := markdownInput("greet")
	updated.Instructions = "Say hello."
	_, err := application.NewUpdateSkill(f.deps).Execute(ctx, "lex", updated)
	require.NoError(t, err)

	_, err = application.NewRevertChange(f.deps.Memory).Execute(ctx, "lex", create.ID())
	assert.ErrorIs(t, err, berrors.ErrRevertConflict)
	skill, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, "Say hello.", skill.Instructions(), "the later edit is kept")
}

// createMarkdownSkill stores a markdown skill "greet" of bot lex as the user.
func createMarkdownSkill(f skillFixture, name string) error {
	_, err := application.NewCreateSkill(f.deps).Execute(context.Background(), "lex", markdownInput(name))
	return err
}
