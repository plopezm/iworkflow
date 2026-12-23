package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// holdUntilCancelled is an answer that never ends on its own: the model call returns only when its context is cancelled.
func holdUntilCancelled(env chatEnv) {
	env.runner.run = func(ctx context.Context, _ application.RunInput) (application.RunResult, error) {
		<-ctx.Done()
		return application.RunResult{}, fmt.Errorf("run bot: %w", ctx.Err())
	}
}

// Deleting a bot while its answer is held ends the answer before the bot's file is removed, so no late ending writes the file
// back.
func TestDeleteBotEndsAHeldAnswerAndLeavesNoFileBehind(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	holdUntilCancelled(env)
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "espera")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*time.Second, 2*time.Millisecond)

	require.NoError(t, application.NewDeleteBot(env.repo, env.stores, nil, env.turns).Execute(context.Background(), "b1"))

	assert.False(t, env.turns.Running("b1", sessionID), "the answer has ended when the deletion returns")
	assert.NotContains(t, env.stores.stores, "b1", "no late ending recreates the bot's memory file")
	assert.Empty(t, env.repo.bots)
}

// StopBot returns only after the answer has recorded its ending, and the ending says the answer was stopped.
func TestStopBotWaitsForTheAnswerToEndAndRecordsIt(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	holdUntilCancelled(env)
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "espera")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*time.Second, 2*time.Millisecond)

	require.NoError(t, env.turns.StopBot(context.Background(), "b1"))

	assert.False(t, env.turns.Running("b1", sessionID))
	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 2)
	assert.Equal(t, application.NoteStopped, messages[1].Content())
}

// While a bot's chat is stopped, its sends are refused before anything is recorded, until the chat is reopened.
func TestStopBotRefusesNewTurnsForThatBotUntilItIsReopened(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	ctx := context.Background()
	require.NoError(t, env.turns.StopBot(ctx, "b1"))

	_, err := env.turns.Send(ctx, "b1", "", "hola")
	assert.ErrorIs(t, err, berrors.ErrChatStopped)
	assert.Empty(t, env.runner.Inputs(), "a refused send starts no turn")

	env.turns.ReopenBot("b1")
	sessionID, err := env.turns.Send(ctx, "b1", "", "hola")
	require.NoError(t, err)
	waitIdle(t, env, sessionID)
}

// A shutdown between the recording of a message and the start of its answer: the message is stored, so the send is not refused,
// and Run returns only after the ending of that answer is recorded.
func TestAShutdownBetweenRecordingAndStartingKeepsTheSendAndWaitsForItsEnding(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- env.turns.Run(ctx) }()
	require.Eventually(t, env.turns.Accepting, 5*time.Second, time.Millisecond, "the chat never started")
	holdUntilCancelled(env)
	store, err := env.stores.Open(context.Background(), "b1")
	require.NoError(t, err)
	store.(*fakeMemoryStore).afterAppend = func(message models.Message) {
		if message.Role() != models.RoleUser {
			return
		}
		// The shutdown lands right after the message is stored and before its answer starts.
		stop()
		require.Eventually(t, func() bool { return !env.turns.Accepting() }, 5*time.Second, time.Millisecond, "Run did not start to stop")
	}

	sessionID, err := env.turns.Send(context.Background(), "b1", "", "hola")

	require.NoError(t, err, "the message is stored, so the send is not refused")
	require.NoError(t, <-done, "Run returns once the answer has recorded its ending")
	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 2)
	assert.Equal(t, application.NoteInterrupted, messages[1].Content())
	assert.False(t, env.turns.Running("b1", sessionID))
}

// An ending that cannot be recorded is not dropped silently: the log names the failure and the error of the answer.
func TestAnEndingThatCannotBeRecordedIsLoggedWithTheAnswersError(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	env.runner.run = func(context.Context, application.RunInput) (application.RunResult, error) {
		// The user's message is already stored; the store refuses the note that would say how the answer ended.
		env.stores.stores["b1"].failWrite = errDisk
		return application.RunResult{}, errors.New("provider down")
	}
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "uno")
	require.NoError(t, err)

	waitIdle(t, env, sessionID)

	logged := logs.String()
	assert.Contains(t, logged, "provider down", "the error of the answer is logged")
	assert.Contains(t, logged, errDisk.Error(), "the error that kept the ending from being recorded is logged")
}
