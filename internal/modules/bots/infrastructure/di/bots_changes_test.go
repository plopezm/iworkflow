package di_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// changesOf returns the history of the bot through the use case, newest first.
func changesOf(t *testing.T, ctx context.Context, module *di.Module, botID string) []models.Change {
	t.Helper()
	changes, err := module.ListChanges.Execute(ctx, botID, 0)
	require.NoError(t, err)
	return changes
}

// memoriesOf returns the content of each memory of the bot, keyed by id, through the use case.
func memoriesOf(t *testing.T, ctx context.Context, module *di.Module, botID string) map[string]string {
	t.Helper()
	memories, err := module.ListMemories.Execute(ctx, botID)
	require.NoError(t, err)
	contents := make(map[string]string, len(memories))
	for _, memory := range memories {
		contents[memory.ID()] = memory.Content()
	}
	return contents
}

// changeTo returns the id of the newest change on the entity with the given key and action.
func changeTo(t *testing.T, changes []models.Change, key string, action models.ChangeAction) string {
	t.Helper()
	for _, change := range changes {
		if change.Key() == key && change.Action() == action {
			return change.ID()
		}
	}
	t.Fatalf("no %s change of %s in the history", action, key)
	return ""
}

// historyFixture stores a bot with one memory that was created and then edited: the history holds the create and the update.
type historyFixture struct {
	module   *di.Module
	router   chi.Router
	ctx      context.Context
	botID    string
	memoryID string
	base     string
}

func newHistoryFixture(t *testing.T) historyFixture {
	t.Helper()
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, answerServer(t, "ok").URL)
	r := chi.NewRouter()
	module.Routes(r)
	f := historyFixture{module: module, router: r, ctx: ctx, botID: botID, base: "/bots/bot/" + botID}
	serve(t, r, http.MethodPost, f.base+"/memory/save", url.Values{"content": {"<b>Prefiere</b> el té"}})
	memories := memoriesOf(t, ctx, module, botID)
	require.Len(t, memories, 1)
	for id := range memories {
		f.memoryID = id
	}
	serve(t, r, http.MethodPost, f.base+"/memory/save", url.Values{"memory_id": {f.memoryID}, "content": {"Prefiere el café"}})
	return f
}

// The history lists the changes newest first, and shows the stored text escaped: markup the bot wrote is text, not markup.
func TestChangesScreenListsTheHistoryNewestFirstWithEscapedText(t *testing.T) {
	f := newHistoryFixture(t)
	changes := changesOf(t, f.ctx, f.module, f.botID)
	require.Len(t, changes, 2)

	screen := serve(t, f.router, http.MethodGet, f.base+"/changes/screen", nil)
	assert.Contains(t, screen, "data-bot-changes")
	assert.Contains(t, screen, "Prefiere el café", "the summary of the change shows the text it left")
	assert.Contains(t, screen, "&lt;b&gt;Prefiere&lt;/b&gt; el té", "the text before the change is escaped")
	assert.NotContains(t, screen, "<b>Prefiere", "stored markup is never rendered")
	newest := strings.Index(screen, `data-change="`+changes[0].ID()+`"`)
	oldest := strings.Index(screen, `data-change="`+changes[1].ID()+`"`)
	require.GreaterOrEqual(t, newest, 0)
	require.GreaterOrEqual(t, oldest, 0)
	assert.Less(t, newest, oldest, "the newest change comes first")
}

// Asking to undo opens the confirmation and changes nothing: the text stays and the history does not grow.
func TestAskingToUndoOpensTheConfirmationAndChangesNothing(t *testing.T) {
	f := newHistoryFixture(t)
	before := changesOf(t, f.ctx, f.module, f.botID)
	update := changeTo(t, before, f.memoryID, models.ActionUpdate)

	confirm := serve(t, f.router, http.MethodGet, f.base+"/changes/"+update+"/confirm", nil)
	assert.Contains(t, confirm, "data-change-confirm-question")
	assert.Contains(t, confirm, `hx-post="`+f.base+`/changes/`+update+`/revert"`)
	assert.Equal(t, "Prefiere el café", memoriesOf(t, f.ctx, f.module, f.botID)[f.memoryID])
	assert.Len(t, changesOf(t, f.ctx, f.module, f.botID), len(before))
}

// Undoing an update restores the text it replaced, records the undo as a change of its own, and marks the undone one.
func TestUndoRestoresTheTextAndRecordsTheUndo(t *testing.T) {
	f := newHistoryFixture(t)
	update := changeTo(t, changesOf(t, f.ctx, f.module, f.botID), f.memoryID, models.ActionUpdate)

	answer := serve(t, f.router, http.MethodPost, f.base+"/changes/"+update+"/revert", nil)
	assert.Contains(t, answer, "Change undone.")
	assert.Equal(t, "<b>Prefiere</b> el té", memoriesOf(t, f.ctx, f.module, f.botID)[f.memoryID])

	changes := changesOf(t, f.ctx, f.module, f.botID)
	require.Len(t, changes, 3)
	assert.Equal(t, update, changes[0].Reverts(), "the undo records which change it undoes")
	undone := changeByID(t, changes, update)
	assert.True(t, undone.Reverted(), "the undone change is marked")
	assert.Contains(t, answer, "Undone", "the undone change is shown as undone")
	assert.NotContains(t, answer, `hx-post="`+f.base+`/changes/`+update+`/revert"`, "an undone change cannot be undone again from the list")
}

// Undoing the same change again is refused kindly and rewrites nothing.
func TestRepeatedUndoIsRefusedAndTheStoredStateStaysAsItIs(t *testing.T) {
	f := newHistoryFixture(t)
	update := changeTo(t, changesOf(t, f.ctx, f.module, f.botID), f.memoryID, models.ActionUpdate)
	serve(t, f.router, http.MethodPost, f.base+"/changes/"+update+"/revert", nil)
	afterFirst := memoriesOf(t, f.ctx, f.module, f.botID)
	countAfterFirst := len(changesOf(t, f.ctx, f.module, f.botID))

	again := serve(t, f.router, http.MethodPost, f.base+"/changes/"+update+"/revert", nil)
	assert.Contains(t, again, "This change was already undone.")
	assert.Equal(t, afterFirst, memoriesOf(t, f.ctx, f.module, f.botID), "a refused undo leaves the memory as it was")
	assert.Len(t, changesOf(t, f.ctx, f.module, f.botID), countAfterFirst, "a refused undo records nothing")

	asked := serve(t, f.router, http.MethodGet, f.base+"/changes/"+update+"/confirm", nil)
	assert.Contains(t, asked, "This change was already undone.", "an undone change does not open its confirmation")
	assert.NotContains(t, asked, "data-change-confirm-question")
}

// When a later change touched the memory, the undo is refused with the reason in plain words, and the memory keeps the later
// text: a refused undo never overwrites later work.
func TestUndoThatConflictsWithALaterChangeIsRefusedAndNothingIsRewritten(t *testing.T) {
	f := newHistoryFixture(t)
	create := changeTo(t, changesOf(t, f.ctx, f.module, f.botID), f.memoryID, models.ActionCreate)
	before := memoriesOf(t, f.ctx, f.module, f.botID)
	countBefore := len(changesOf(t, f.ctx, f.module, f.botID))

	answer := serve(t, f.router, http.MethodPost, f.base+"/changes/"+create+"/revert", nil)
	assert.Contains(t, answer, "Undo the most recent change on it first")
	assert.NotContains(t, answer, "conflicts with a later change", "the raw error is not shown")
	assert.Equal(t, before, memoriesOf(t, f.ctx, f.module, f.botID), "the later text stays")
	assert.Len(t, changesOf(t, f.ctx, f.module, f.botID), countBefore)
	assert.False(t, changeByID(t, changesOf(t, f.ctx, f.module, f.botID), create).Reverted(), "the refused change is not marked")
}

// Undoing a create removes the memory, as the history promises, when nothing changed it since.
func TestUndoOfACreateRemovesTheMemoryWhenNothingChangedIt(t *testing.T) {
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, answerServer(t, "ok").URL)
	r := chi.NewRouter()
	module.Routes(r)
	base := "/bots/bot/" + botID
	serve(t, r, http.MethodPost, base+"/memory/save", url.Values{"content": {"Dato único"}})
	var memoryID string
	for id := range memoriesOf(t, ctx, module, botID) {
		memoryID = id
	}
	create := changeTo(t, changesOf(t, ctx, module, botID), memoryID, models.ActionCreate)

	answer := serve(t, r, http.MethodPost, base+"/changes/"+create+"/revert", nil)
	assert.Contains(t, answer, "Change undone.")
	assert.Empty(t, memoriesOf(t, ctx, module, botID))
}

// A change the history does not have is refused, and nothing is written.
func TestUndoOfAnUnknownChangeIsRefused(t *testing.T) {
	f := newHistoryFixture(t)
	before := memoriesOf(t, f.ctx, f.module, f.botID)
	count := len(changesOf(t, f.ctx, f.module, f.botID))

	answer := serve(t, f.router, http.MethodPost, f.base+"/changes/chg-missing/revert", nil)
	assert.Contains(t, answer, "no longer in the history")
	assert.Equal(t, before, memoriesOf(t, f.ctx, f.module, f.botID))
	assert.Len(t, changesOf(t, f.ctx, f.module, f.botID), count)
}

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

// A bot deleted meanwhile (in another tab, say) leaves its history open: the screen and the undo say so in plain words, and
// the raw error is not shown.
func TestHistoryOfADeletedBotSaysSoKindly(t *testing.T) {
	f := newHistoryFixture(t)
	update := changeTo(t, changesOf(t, f.ctx, f.module, f.botID), f.memoryID, models.ActionUpdate)
	require.NoError(t, f.module.DeleteBot.Execute(f.ctx, f.botID))

	screen := serve(t, f.router, http.MethodGet, f.base+"/changes/screen", nil)
	assert.Contains(t, screen, "This bot no longer exists.")
	assert.NotContains(t, screen, "bot not found", "the raw error is not shown")

	answer := serve(t, f.router, http.MethodPost, f.base+"/changes/"+update+"/revert", nil)
	assert.Contains(t, answer, "This bot no longer exists.")
	assert.NotContains(t, answer, "bot not found", "the raw error is not shown")
}
