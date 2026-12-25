package tasks_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// storedBtwQuestion is a streaming btw question of the task, asked at the given instant.
// storedBtwQuestion is the first question of a new conversation: its id names the conversation too.
func storedBtwQuestion(t *testing.T, taskID models.TaskID, question string, asked time.Time) models.StoredBtwQuestion {
	t.Helper()
	id := uuid.NewString()
	return models.StoredBtwQuestion{
		ID:             id,
		ConversationID: id,
		TaskID:         taskID,
		Question:       question,
		Status:         models.BtwTurnStreaming,
		AskedAt:        asked,
	}
}

// followUpBtwQuestion is a turn asked in the conversation of the first question.
func followUpBtwQuestion(t *testing.T, taskID models.TaskID, conversationID string, question string, asked time.Time) models.StoredBtwQuestion {
	t.Helper()
	turn := storedBtwQuestion(t, taskID, question, asked)
	turn.ConversationID = conversationID
	return turn
}

// findTurn returns the stored turn of the task with the id, or nil when the task holds none.
func findTurn(repo *Repo, taskID models.TaskID, id string) (*models.StoredBtwQuestion, error) {
	listed, err := repo.BtwQuestions.ListByTask(bg(), taskID)
	if err != nil {
		return nil, err
	}
	for i := range listed {
		if listed[i].ID == id {
			return &listed[i], nil
		}
	}
	return nil, nil
}

// addBtwQuestion stores the question and fails the test on error.
func addBtwQuestion(t *testing.T, repo *Repo, question models.StoredBtwQuestion) {
	t.Helper()
	require.NoError(t, repo.BtwQuestions.Add(bg(), question))
}

// answeredBtwQuestion stores a question and ends it with an answer.
func answeredBtwQuestion(t *testing.T, repo *Repo, taskID models.TaskID, question string) models.StoredBtwQuestion {
	t.Helper()
	stored := storedBtwQuestion(t, taskID, question, fixedClock)
	addBtwQuestion(t, repo, stored)
	require.NoError(t, repo.BtwQuestions.Finish(bg(), stored.ID, models.BtwTurnDone, "respuesta", "", fixedClock.Add(time.Minute)))
	return stored
}

// The questions of a task come back newest first, and one is found by its stable id.
func TestBtwQuestionsListNewestFirstAndFindById(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, insertWorkspace(t, repo.DB, "/repos/btw"), "uno", models.StatusIdle)
	insertTask(t, repo, task)
	first := storedBtwQuestion(t, task.ID, "¿Qué cambió?", fixedClock)
	second := storedBtwQuestion(t, task.ID, "¿Y el test?", fixedClock)
	addBtwQuestion(t, repo, first)
	addBtwQuestion(t, repo, second)

	listed, err := repo.BtwQuestions.ListByTask(bg(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, second.ID, listed[0].ID, "the newest question comes first, even when both share an instant")
	assert.Equal(t, first.ID, listed[1].ID)

	found, err := findTurn(repo, task.ID, first.ID)
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, first.ID, found.ID)
	assert.Equal(t, task.ID, found.TaskID)
	assert.Equal(t, "¿Qué cambió?", found.Question)
	assert.Equal(t, models.BtwTurnStreaming, found.Status)
	assert.Empty(t, found.Answer)
	assert.Nil(t, found.EndedAt)
	assert.True(t, found.AskedAt.Equal(fixedClock), "asked at %s", found.AskedAt)

	missing, err := findTurn(repo, task.ID, uuid.NewString())
	require.NoError(t, err)
	assert.Nil(t, missing)
}

// Ending a question stores its answer once; a later end does not overwrite it.
func TestBtwQuestionFinishStoresTheEndOnce(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, insertWorkspace(t, repo.DB, "/repos/btw"), "uno", models.StatusIdle)
	insertTask(t, repo, task)
	question := storedBtwQuestion(t, task.ID, "¿Qué?", fixedClock)
	addBtwQuestion(t, repo, question)
	endedAt := fixedClock.Add(time.Minute)

	require.NoError(t, repo.BtwQuestions.Finish(bg(), question.ID, models.BtwTurnDone, "Hola mundo", "", endedAt))
	require.NoError(t, repo.BtwQuestions.Finish(bg(), question.ID, models.BtwTurnFailed, "", "tarde", endedAt.Add(time.Hour)))

	found, err := findTurn(repo, task.ID, question.ID)
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, models.BtwTurnDone, found.Status)
	assert.Equal(t, "Hola mundo", found.Answer)
	assert.Empty(t, found.Error)
	require.NotNil(t, found.EndedAt)
	assert.True(t, found.EndedAt.Equal(endedAt), "ended at %s", found.EndedAt)
}

// After a restart, every question still streaming is failed; ended questions are left alone.
func TestBtwQuestionsFailTheStreamingOnesAfterARestart(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, insertWorkspace(t, repo.DB, "/repos/btw"), "uno", models.StatusIdle)
	insertTask(t, repo, task)
	streaming := storedBtwQuestion(t, task.ID, "¿Sigue?", fixedClock)
	addBtwQuestion(t, repo, streaming)
	answered := answeredBtwQuestion(t, repo, task.ID, "¿Y eso?")

	failed, err := repo.BtwQuestions.FailStreaming(bg(), "the answer was interrupted by a restart", fixedClock.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, failed, "only the streaming question is failed")

	interrupted, err := findTurn(repo, task.ID, streaming.ID)
	require.NoError(t, err)
	require.NotNil(t, interrupted)
	assert.Equal(t, models.BtwTurnFailed, interrupted.Status)
	assert.Equal(t, "the answer was interrupted by a restart", interrupted.Error)
	require.NotNil(t, interrupted.EndedAt)

	kept, err := findTurn(repo, task.ID, answered.ID)
	require.NoError(t, err)
	require.NotNil(t, kept)
	assert.Equal(t, models.BtwTurnDone, kept.Status)
	assert.Equal(t, "respuesta", kept.Answer)
}

// A question needs its task; the foreign key refuses one for a task that does not exist.
func TestBtwQuestionAddRefusesAMissingTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	missing := storedBtwQuestion(t, mustTaskID(t), "¿Qué?", fixedClock)

	require.Error(t, repo.BtwQuestions.Add(bg(), missing))
	listed, err := repo.BtwQuestions.ListByTask(bg(), missing.TaskID)
	require.NoError(t, err)
	assert.Empty(t, listed)
}

// Deleting a task through the repository removes its btw questions and leaves the others.
func TestDeletingATaskRemovesItsBtwQuestionsOnly(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/btw")
	doomed := newTask(t, workspaceID, "uno", models.StatusBacklog)
	kept := newTask(t, workspaceID, "dos", models.StatusBacklog)
	insertTask(t, repo, doomed)
	insertTask(t, repo, kept)
	answeredBtwQuestion(t, repo, doomed.ID, "¿Uno?")
	addBtwQuestion(t, repo, storedBtwQuestion(t, doomed.ID, "¿Dos?", fixedClock))
	keptQuestion := answeredBtwQuestion(t, repo, kept.ID, "¿Otra?")

	deleted, err := repo.Tasks.DeleteIfBacklog(bg(), doomed.ID)
	require.NoError(t, err)
	require.True(t, deleted)

	gone, err := repo.BtwQuestions.ListByTask(bg(), doomed.ID)
	require.NoError(t, err)
	assert.Empty(t, gone, "the questions of the deleted task are removed")
	stays, err := repo.BtwQuestions.ListByTask(bg(), kept.ID)
	require.NoError(t, err)
	require.Len(t, stays, 1, "the questions of the other task stay")
	assert.Equal(t, keptQuestion.ID, stays[0].ID)
}

// Every path that deletes tasks in bulk (workspace removal, prune of merged tasks) removes their questions.
func TestDeletingTasksInBulkRemovesTheirBtwQuestions(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/bulk")
	backlog := newTask(t, workspaceID, "uno", models.StatusBacklog)
	insertTask(t, repo, backlog)
	answeredBtwQuestion(t, repo, backlog.ID, "¿Workspace?")

	ids, deleted, err := repo.Tasks.DeleteInactiveByWorkspace(bg(), workspaceID)
	require.NoError(t, err)
	require.True(t, deleted)
	require.Len(t, ids, 1)
	gone, err := repo.BtwQuestions.ListByTask(bg(), backlog.ID)
	require.NoError(t, err)
	assert.Empty(t, gone, "removing the workspace tasks removes their questions")

	merged := newTask(t, workspaceID, "dos", models.StatusMerged)
	merged.UpdatedAt = fixedClock.Add(-48 * time.Hour)
	insertTask(t, repo, merged)
	answeredBtwQuestion(t, repo, merged.ID, "¿Prune?")

	pruned, err := repo.Tasks.DeleteMergedBefore(bg(), fixedClock)
	require.NoError(t, err)
	require.Len(t, pruned, 1)
	gone, err = repo.BtwQuestions.ListByTask(bg(), merged.ID)
	require.NoError(t, err)
	assert.Empty(t, gone, "pruning the merged task removes its questions")
}

// Ending a task by merging keeps its questions: only deleting the task, or the start-over that forgets them, removes them.
func TestMergingATaskKeepsItsBtwQuestions(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/end")
	ended := newTask(t, workspaceID, "uno", models.StatusRunning)
	insertTask(t, repo, ended)
	endedQuestion := answeredBtwQuestion(t, repo, ended.ID, "¿Final?")

	require.NoError(t, repo.Tasks.UpdateStatus(bg(), ended.ID, models.StatusMerged, nil))

	afterEnd, err := repo.BtwQuestions.ListByTask(bg(), ended.ID)
	require.NoError(t, err)
	require.Len(t, afterEnd, 1, "a merged task keeps its questions")
	assert.Equal(t, endedQuestion.ID, afterEnd[0].ID)
}

// DeleteByTask removes the questions of that task only, and a question that ends after the deletion is not written back.
func TestDeleteByTaskRemovesOnlyThatTasksQuestionsAndNeverWritesThemBack(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/forget")
	doomed := newTask(t, workspaceID, "uno", models.StatusIdle)
	kept := newTask(t, workspaceID, "dos", models.StatusIdle)
	insertTask(t, repo, doomed)
	insertTask(t, repo, kept)
	answeredBtwQuestion(t, repo, doomed.ID, "¿Uno?")
	streaming := storedBtwQuestion(t, doomed.ID, "¿Dos?", fixedClock)
	addBtwQuestion(t, repo, streaming)
	keptQuestion := answeredBtwQuestion(t, repo, kept.ID, "¿Otra?")

	require.NoError(t, repo.BtwQuestions.DeleteByTask(bg(), doomed.ID))
	require.NoError(t, repo.BtwQuestions.DeleteByTask(bg(), newTaskID(t)), "a task without questions is fine")

	gone, err := repo.BtwQuestions.ListByTask(bg(), doomed.ID)
	require.NoError(t, err)
	assert.Empty(t, gone, "the questions of the deleted task are removed")
	require.NoError(t, repo.BtwQuestions.Finish(bg(), streaming.ID, models.BtwTurnFailed, "", "the answer was stopped", fixedClock))
	found, err := findTurn(repo, doomed.ID, streaming.ID)
	require.NoError(t, err)
	assert.Nil(t, found, "a question that ends after its deletion is not written back")
	stays, err := repo.BtwQuestions.ListByTask(bg(), kept.ID)
	require.NoError(t, err)
	require.Len(t, stays, 1, "the questions of the other task stay")
	assert.Equal(t, keptQuestion.ID, stays[0].ID)
}

// mustTaskID returns a task id that no row holds.
func mustTaskID(t *testing.T) models.TaskID {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return id
}

// A conversation is read on its own: its turns come oldest first, the turns of other conversations and of other tasks
// stay out, and a conversation that does not exist is empty. Each turn keeps the id of its conversation.
func TestBtwConversationTurnsAreReadTogetherOldestFirst(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/conversation")
	task := newTask(t, workspaceID, "uno", models.StatusIdle)
	other := newTask(t, workspaceID, "dos", models.StatusIdle)
	insertTask(t, repo, task)
	insertTask(t, repo, other)

	first := answeredBtwQuestion(t, repo, task.ID, "¿Qué cambió?")
	otherFirst := answeredBtwQuestion(t, repo, task.ID, "¿Y en otra ventana?")
	followUp := followUpBtwQuestion(t, task.ID, first.ID, "¿Y los tests?", fixedClock.Add(2*time.Minute))
	addBtwQuestion(t, repo, followUp)

	turns, err := repo.BtwQuestions.ListByConversation(bg(), task.ID, first.ID)
	require.NoError(t, err)
	require.Len(t, turns, 2, "the conversation holds its first question and its follow-up, and no other")
	assert.Equal(t, first.ID, turns[0].ID, "the first question comes first")
	assert.Equal(t, followUp.ID, turns[1].ID, "the follow-up comes after it")
	assert.Equal(t, first.ID, turns[1].ConversationID, "a follow-up keeps the conversation of its first question")
	assert.Equal(t, models.BtwTurnStreaming, turns[1].Status)

	own, err := repo.BtwQuestions.ListByConversation(bg(), task.ID, otherFirst.ID)
	require.NoError(t, err)
	require.Len(t, own, 1)
	assert.Equal(t, otherFirst.ID, own[0].ID)

	missing, err := repo.BtwQuestions.ListByConversation(bg(), task.ID, uuid.NewString())
	require.NoError(t, err)
	assert.Empty(t, missing, "a conversation that does not exist has no turns")

	foreign, err := repo.BtwQuestions.ListByConversation(bg(), other.ID, first.ID)
	require.NoError(t, err)
	assert.Empty(t, foreign, "a conversation is read only through its own task")
}
