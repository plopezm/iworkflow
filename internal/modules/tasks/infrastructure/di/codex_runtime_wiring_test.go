package di

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// recordingTerminal is the terminal port of the wiring test: it records the argv of every spawn.
type recordingTerminal struct {
	spawns [][]string
}

func (r *recordingTerminal) Spawn(_ context.Context, _ models.TaskID, argv []string, _ []outbound.InteractiveEnvVar, _ string, _ models.ResourceLimits) (string, error) {
	r.spawns = append(r.spawns, argv)
	return "session", nil
}

func (r *recordingTerminal) Close(_ context.Context, _ models.TaskID) error { return nil }

func (r *recordingTerminal) SessionOf(_ models.TaskID) (string, bool) { return "", false }

func (r *recordingTerminal) SetExitHandler(_ func(models.TaskID, *int32)) {}

// noEventSink is the sink of the wiring test: it is never given an event, since the launches here never end.
type noEventSink struct{}

func (noEventSink) Handle(_ context.Context, _ models.TaskID, _ models.AgentEvent) {}

// The codex runtime is wired as a terminal UI: every launch runs `codex` in the terminal port, because codex has no chat yet.
func TestCodexIsWiredAsATerminalRuntime(t *testing.T) {
	term := &recordingTerminal{}
	router, err := newAgentRuntime(RuntimeBinaries{Claude: "/bin/claude", Codex: "/opt/codex"}, nil, term, nil, "", "")
	require.NoError(t, err)
	codex, err := models.ParseRuntimeID("codex")
	require.NoError(t, err)
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, router.Start(ctx, taskID, "/wt", false, models.LaunchOptions{Runtime: &codex, Interactive: true}, noEventSink{}))
	require.NoError(t, router.Send(ctx, taskID, models.PromptCommand{Message: "hola"}))
	assert.Equal(t, [][]string{{"/opt/codex", "--", "hola"}}, term.spawns)

	// A codex launch that does not ask for the terminal still runs in it: codex has no chat, so no launch reaches the refusing
	// chat adapter.
	otherTask, err := models.NewTaskID()
	require.NoError(t, err)
	require.NoError(t, router.Start(ctx, otherTask, "/wt", false, models.LaunchOptions{Runtime: &codex}, noEventSink{}))
	require.NoError(t, router.Send(ctx, otherTask, models.PromptCommand{Message: "adios"}))
	assert.Equal(t, [][]string{{"/opt/codex", "--", "hola"}, {"/opt/codex", "--", "adios"}}, term.spawns)
}
