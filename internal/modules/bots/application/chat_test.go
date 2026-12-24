package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeTurnRunner stands for RunBot: it records the inputs of the turns and runs the test's behaviour, if any.
type fakeTurnRunner struct {
	mu     sync.Mutex
	inputs []application.RunInput
	run    func(ctx context.Context, input application.RunInput) (application.RunResult, error)
}

func (f *fakeTurnRunner) Execute(ctx context.Context, input application.RunInput) (application.RunResult, error) {
	f.mu.Lock()
	f.inputs = append(f.inputs, input)
	run := f.run
	f.mu.Unlock()
	if run == nil {
		return application.RunResult{SessionID: input.SessionID, Text: "ok"}, nil
	}
	return run(ctx, input)
}

// Inputs returns the inputs the runner received, oldest first.
func (f *fakeTurnRunner) Inputs() []application.RunInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.RunInput(nil), f.inputs...)
}

// fakeOpenRequests lists the permission requests the test gives it.
type fakeOpenRequests struct{ requests []outbound.PermissionRequest }

func (f fakeOpenRequests) ListOpenRequests(context.Context, int) ([]outbound.PermissionRequest, error) {
	return f.requests, nil
}

type chatEnv struct {
	repo   *fakeRepo
	stores *fakeMemoryStores
	mem    application.MemoryDeps
	runner *fakeTurnRunner
	turns  *application.ChatTurns
}

func newChatEnv(t *testing.T, requests ...outbound.PermissionRequest) chatEnv {
	t.Helper()
	repo := newFakeRepo()
	stores := newFakeMemoryStores()
	mem := application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: &fakeEmbedders{embedder: &fakeEmbedder{}},
		Clock: fixedClock{at: runNow}, IDs: &sequenceIDs{},
	}
	runner := &fakeTurnRunner{}
	turns := application.NewChatTurns(application.ChatDeps{
		Bots: repo, Memory: mem, Runner: runner, Permissions: fakeOpenRequests{requests: requests},
	})
	return chatEnv{repo: repo, stores: stores, mem: mem, runner: runner, turns: turns}
}

// addChatBot stores a bot "b1" that can chat. paused stores it paused.
func addChatBot(t *testing.T, env chatEnv, paused bool) {
	t.Helper()
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work", Paused: paused,
	})
	require.NoError(t, err)
	env.repo.bots[bot.ID()] = bot
}

// startChat runs the turns until the test ends, and checks that Run returned without an error.
func startChat(t *testing.T, env chatEnv) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- env.turns.Run(ctx) }()
	require.Eventually(t, env.turns.Accepting, 5*time.Second, time.Millisecond, "the chat never started")
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
}

// waitIdle waits until no turn of the conversation is in progress.
func waitIdle(t *testing.T, env chatEnv, sessionID string) {
	t.Helper()
	require.Eventually(t, func() bool { return !env.turns.Running("b1", sessionID) }, 5*1e9, 2*1e6, "the turn did not end")
}

// transcriptOf returns the stored messages of a conversation, oldest first.
func transcriptOf(t *testing.T, env chatEnv, sessionID string) []models.Message {
	t.Helper()
	conversation, err := env.turns.Transcript(context.Background(), "b1", sessionID)
	require.NoError(t, err)
	return conversation.Messages
}

func TestSendStartsATurnInANewConversationAndRecordsTheMessageFirst(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)

	sessionID, err := env.turns.Send(context.Background(), "b1", "", "hola")

	require.NoError(t, err)
	require.NotEmpty(t, sessionID)
	waitIdle(t, env, sessionID)
	inputs := env.runner.Inputs()
	require.Len(t, inputs, 1)
	assert.Equal(t, sessionID, inputs[0].SessionID)
	assert.Equal(t, "hola", inputs[0].Text)
	assert.Equal(t, models.SessionChat, inputs[0].Kind)
	assert.True(t, inputs[0].UserRecorded, "the message is recorded before the turn starts, so the screen shows it at once")
	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 1)
	assert.Equal(t, models.RoleUser, messages[0].Role())
	assert.Equal(t, "hola", messages[0].Content())
}

func TestSendRefusesASecondTurnInTheSameConversationAndRecordsNothing(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	release := make(chan struct{})
	env.runner.run = func(ctx context.Context, input application.RunInput) (application.RunResult, error) {
		select {
		case <-release:
			return application.RunResult{SessionID: input.SessionID, Text: "listo"}, nil
		case <-ctx.Done():
			return application.RunResult{}, fmt.Errorf("run bot: %w", ctx.Err())
		}
	}
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "primera")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*1e9, 2*1e6)

	_, err = env.turns.Send(context.Background(), "b1", sessionID, "segunda")

	assert.ErrorIs(t, err, berrors.ErrTurnInProgress)
	assert.Len(t, transcriptOf(t, env, sessionID), 1, "the refused message must not be stored")
	close(release)
	waitIdle(t, env, sessionID)
}

func TestSendRefusesWhatCannotRunBeforeAnythingIsRecorded(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	ctx := context.Background()

	_, emptyErr := env.turns.Send(ctx, "b1", "", "   ")
	assert.ErrorIs(t, emptyErr, berrors.ErrEmptyMessage)

	_, missingErr := env.turns.Send(ctx, "b1", "missing-1", "hola")
	assert.ErrorIs(t, missingErr, berrors.ErrSessionNotFound)

	_, botErr := env.turns.Send(ctx, "nope", "", "hola")
	assert.ErrorIs(t, botErr, berrors.ErrBotNotFound)

	// A scheduled run is not a conversation: its id is refused as a missing conversation.
	cron, err := application.NewRecordMessage(env.mem).Execute(ctx, "b1", application.MessageInput{
		Kind: models.SessionCron, Role: models.RoleUser, Content: "tarea",
	})
	require.NoError(t, err)
	_, cronErr := env.turns.Send(ctx, "b1", cron.SessionID(), "hola")
	assert.ErrorIs(t, cronErr, berrors.ErrSessionNotFound)

	assert.Empty(t, env.runner.Inputs(), "a refused message starts no turn")
}

func TestSendRefusesAPausedBot(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, true)
	startChat(t, env)

	_, err := env.turns.Send(context.Background(), "b1", "", "hola")

	assert.ErrorIs(t, err, berrors.ErrBotPaused)
	assert.Empty(t, env.runner.Inputs())
}

func TestSendBeforeTheChatRunsIsRefused(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)

	_, err := env.turns.Send(context.Background(), "b1", "", "hola")

	assert.ErrorIs(t, err, berrors.ErrChatStopped)
}

func TestStopCancelsTheTurnAndRecordsThatItStopped(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	env.runner.run = func(ctx context.Context, _ application.RunInput) (application.RunResult, error) {
		<-ctx.Done()
		return application.RunResult{}, fmt.Errorf("run bot: %w", ctx.Err())
	}
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "espera")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*1e9, 2*1e6)

	require.NoError(t, env.turns.Stop(context.Background(), "b1", sessionID))

	waitIdle(t, env, sessionID)
	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 2)
	assert.Equal(t, models.RoleSystem, messages[1].Role())
	assert.Equal(t, application.NoteStopped, messages[1].Content())
}

func TestStopWhenNothingRunsIsRefused(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)

	err := env.turns.Stop(context.Background(), "b1", "s-idle")

	assert.ErrorIs(t, err, berrors.ErrTurnNotRunning)
}

func TestAFailedTurnRecordsItsErrorAndAnEmptyAnswerIsSaidSo(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	ctx := context.Background()
	env.runner.run = func(context.Context, application.RunInput) (application.RunResult, error) {
		return application.RunResult{}, errors.New("provider down")
	}
	sessionID, err := env.turns.Send(ctx, "b1", "", "uno")
	require.NoError(t, err)
	waitIdle(t, env, sessionID)

	env.runner.run = func(_ context.Context, input application.RunInput) (application.RunResult, error) {
		return application.RunResult{SessionID: input.SessionID, Text: "   "}, nil
	}
	_, err = env.turns.Send(ctx, "b1", sessionID, "dos")
	require.NoError(t, err)
	waitIdle(t, env, sessionID)

	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 4)
	code, detail, ok := application.ParseNote(messages[1].Content())
	require.True(t, ok)
	assert.Equal(t, application.NoteFailed, code)
	assert.Equal(t, "provider down", detail)
	assert.Equal(t, application.NoteEmpty, messages[3].Content())
}

func TestShuttingDownRecordsTheTurnsItInterruptedAndRefusesNewOnes(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	env.runner.run = func(ctx context.Context, _ application.RunInput) (application.RunResult, error) {
		<-ctx.Done()
		return application.RunResult{}, fmt.Errorf("run bot: %w", ctx.Err())
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- env.turns.Run(ctx) }()
	require.Eventually(t, env.turns.Accepting, 5*time.Second, time.Millisecond, "the chat never started")
	sessionID, err := env.turns.Send(context.Background(), "b1", "", "larga")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*1e9, 2*1e6)

	stop()

	require.NoError(t, <-done, "Run returns once the turns have returned")
	assert.False(t, env.turns.Running("b1", sessionID))
	messages := transcriptOf(t, env, sessionID)
	require.Len(t, messages, 2)
	assert.Equal(t, application.NoteInterrupted, messages[1].Content())
	_, err = env.turns.Send(context.Background(), "b1", "", "otra")
	assert.ErrorIs(t, err, berrors.ErrChatStopped)
}

func TestRunOfAChatRefusesASecondRun(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- env.turns.Run(ctx) }()
	// Sending is refused until the chat runs: the first send that is not refused proves that Run has started.
	require.Eventually(t, func() bool {
		_, err := env.turns.Send(context.Background(), "b1", "", "hola")
		return !errors.Is(err, berrors.ErrChatStopped)
	}, 5*1e9, 2*1e6)

	err := env.turns.Run(context.Background())

	assert.ErrorIs(t, err, berrors.ErrChatRunning)
	stop()
	require.NoError(t, <-done)
}

func TestSessionsListTheChatConversationsNewestFirstWithTheirFirstMessage(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	ctx := context.Background()
	first, err := env.turns.Send(ctx, "b1", "", "primera conversación")
	require.NoError(t, err)
	waitIdle(t, env, first)
	second, err := env.turns.Send(ctx, "b1", "", "segunda conversación")
	require.NoError(t, err)
	waitIdle(t, env, second)
	cron, err := application.NewRecordMessage(env.mem).Execute(ctx, "b1", application.MessageInput{
		Kind: models.SessionCron, Role: models.RoleUser, Content: "una programación",
	})
	require.NoError(t, err)
	_, err = env.turns.Send(ctx, "b1", first, "vuelvo a escribir")
	require.NoError(t, err)
	waitIdle(t, env, first)

	sessions, err := env.turns.Sessions(ctx, "b1")

	require.NoError(t, err)
	require.Len(t, sessions, 2, "the scheduled run is not a conversation")
	assert.Equal(t, first, sessions[0].Session().ID(), "the conversation written to last comes first")
	assert.Equal(t, "primera conversación", sessions[0].FirstUser())
	assert.Equal(t, second, sessions[1].Session().ID())
	assert.Equal(t, "segunda conversación", sessions[1].FirstUser())
	for _, session := range sessions {
		assert.NotEqual(t, cron.SessionID(), session.Session().ID())
	}
}

func TestTranscriptOfAScheduledRunIsNotAConversation(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	cron, err := application.NewRecordMessage(env.mem).Execute(context.Background(), "b1", application.MessageInput{
		Kind: models.SessionCron, Role: models.RoleUser, Content: "una programación",
	})
	require.NoError(t, err)

	_, err = env.turns.Transcript(context.Background(), "b1", cron.SessionID())

	assert.ErrorIs(t, err, berrors.ErrSessionNotFound)
}

func TestPendingPermissionsAreTheOpenRequestsOfThisBotOnly(t *testing.T) {
	env := newChatEnv(t,
		outbound.PermissionRequest{ID: "p1", Actor: "b1", Action: "read", Target: "/etc/hosts"},
		outbound.PermissionRequest{ID: "p2", Actor: "b2", Action: "read", Target: "/etc/passwd"},
	)

	pending, err := env.turns.PendingPermissions(context.Background(), "b1")

	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, "p1", pending[0].ID)
}

func TestParseToolOutputReadsTheNameAndStatusOfAStoredOutput(t *testing.T) {
	name, status, ok := application.ParseToolOutput("<tool_output name=\"read\" status=\"ok\" trust=\"untrusted\">\nhola\n</tool_output>")

	assert.True(t, ok)
	assert.Equal(t, "read", name)
	assert.Equal(t, "ok", status)

	_, _, notTool := application.ParseToolOutput("hola")
	assert.False(t, notTool)
}

func TestParseNoteReadsTheCodeAndTheDetailOfANote(t *testing.T) {
	code, detail, ok := application.ParseNote("failed: provider down")
	assert.True(t, ok)
	assert.Equal(t, application.NoteFailed, code)
	assert.Equal(t, "provider down", detail)

	code, detail, ok = application.ParseNote(application.NoteStopped)
	assert.True(t, ok)
	assert.Equal(t, application.NoteStopped, code)
	assert.Empty(t, detail)

	_, _, notNote := application.ParseNote("una respuesta cualquiera")
	assert.False(t, notNote)
}
