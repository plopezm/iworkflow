package application_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// fakeToaster records the toasts the use case asks for.
type fakeToaster struct {
	texts []string
}

func (f *fakeToaster) ShowToast(text string) {
	f.texts = append(f.texts, text)
}

// handleWithToaster wires the real use case over the fakes, with a clock the test moves, and returns the toaster.
func handleWithToaster(repo *fakeRepository, now *time.Time) (*application.HandleAgentEvent, *fakeToaster) {
	lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, fakeWorkspaces{}, func() time.Time { return *now })
	toaster := &fakeToaster{}
	handle := application.NewHandleAgentEvent(lifecycle, func() time.Time { return *now })
	handle.SetToaster(toaster)
	return handle, toaster
}

func terminalTask(mode models.AgentViewMode) models.Task {
	task := newTask(models.StatusRunning)
	task.ViewMode = mode
	return task
}

func notice(level models.NoticeLevel, message string) models.Notice {
	return models.Notice{Level: level, Message: message}
}

// A Notice of a terminal-mode task reaches the toaster, prefixed with the title, and is still recorded in the transcript.
func TestTerminalTaskNoticeReachesTheToaster(t *testing.T) {
	t.Parallel()
	task := terminalTask(models.AgentViewModeTerminal)
	repo := newFakeRepository(task)
	now := fixedNow
	handle, toaster := handleWithToaster(repo, &now)

	require.NoError(t, handle.Execute(context.Background(), task.ID, notice(models.NoticeInfo, "Aviso de prueba")))

	assert.Equal(t, []string{"Arregla el login: Aviso de prueba"}, toaster.texts)
	require.Len(t, repo.events, 1, "the notice stays in the transcript")
}

// A Notice of a chat-mode task gets no toast: its notices already appear in the transcript.
func TestChatTaskNoticeDoesNotReachTheToaster(t *testing.T) {
	t.Parallel()
	task := terminalTask(models.AgentViewModeChat)
	repo := newFakeRepository(task)
	now := fixedNow
	handle, toaster := handleWithToaster(repo, &now)

	require.NoError(t, handle.Execute(context.Background(), task.ID, notice(models.NoticeWarning, "cuidado")))

	assert.Empty(t, toaster.texts)
	require.Len(t, repo.events, 1)
}

// The text is untrusted: its whitespace (line breaks included) collapses and its length is bounded to 300 runes,
// the last one being the ellipsis.
func TestTerminalNoticeTextIsCollapsedAndBounded(t *testing.T) {
	t.Parallel()
	task := terminalTask(models.AgentViewModeTerminal)
	repo := newFakeRepository(task)
	now := fixedNow
	handle, toaster := handleWithToaster(repo, &now)
	long := "línea\n\n  " + strings.Repeat("ñ", 500)

	require.NoError(t, handle.Execute(context.Background(), task.ID, notice(models.NoticeError, long)))

	require.Len(t, toaster.texts, 1)
	text := toaster.texts[0]
	assert.Equal(t, 300, utf8.RuneCountInString(text), "bounded in runes, not bytes")
	assert.True(t, strings.HasSuffix(text, "…"))
	assert.True(t, strings.HasPrefix(text, "Arregla el login: línea ñ"), "line breaks and blanks collapse to one space")
	assert.NotContains(t, text, "\n")
}

// Identical consecutive notices of one task within the window show once; after the window they show again.
func TestIdenticalNoticesOfOneTaskCoalesceWithinTheWindow(t *testing.T) {
	t.Parallel()
	task := terminalTask(models.AgentViewModeTerminal)
	repo := newFakeRepository(task)
	now := fixedNow
	handle, toaster := handleWithToaster(repo, &now)
	idle := notice(models.NoticeInfo, "Claude está esperando")

	require.NoError(t, handle.Execute(context.Background(), task.ID, idle))
	now = now.Add(2 * time.Second)
	require.NoError(t, handle.Execute(context.Background(), task.ID, idle))
	now = now.Add(2 * time.Second)
	require.NoError(t, handle.Execute(context.Background(), task.ID, idle))
	require.Len(t, toaster.texts, 1, "a noisy repeat within the window is one toast")
	require.Len(t, repo.events, 3, "every notice is still recorded")

	now = now.Add(10 * time.Second)
	require.NoError(t, handle.Execute(context.Background(), task.ID, idle))
	assert.Len(t, toaster.texts, 2, "after the window the same notice shows again")
}

// Coalescing compares consecutive texts: a different notice in between shows, and another task never coalesces.
func TestCoalescingKeepsDifferentNoticesAndOtherTasks(t *testing.T) {
	t.Parallel()
	first := terminalTask(models.AgentViewModeTerminal)
	second := terminalTask(models.AgentViewModeTerminal)
	repo := newFakeRepository(first, second)
	now := fixedNow
	handle, toaster := handleWithToaster(repo, &now)
	same := notice(models.NoticeInfo, "igual")

	require.NoError(t, handle.Execute(context.Background(), first.ID, same))
	require.NoError(t, handle.Execute(context.Background(), first.ID, notice(models.NoticeInfo, "otro")))
	require.NoError(t, handle.Execute(context.Background(), first.ID, same))
	require.NoError(t, handle.Execute(context.Background(), second.ID, same))

	assert.Len(t, toaster.texts, 4, "A, B and A again are three toasts of the first task, and the second task shows its own")
}
