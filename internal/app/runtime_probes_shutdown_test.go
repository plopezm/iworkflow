package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Rule: the runtime probes are stopped at shutdown, after the background loops that start them have been stopped, and
// the step waits for them through the module's Close.
func TestShutdownStopsTheRuntimeProbesRightAfterTheLoops(t *testing.T) {
	stopped := 0
	application := &App{stopRuntimeProbes: func() { stopped++ }}

	names := shutdownStepNames(application.shutdownSteps())
	loopsAt := indexOf(names, "stop the background loops")
	probesAt := indexOf(names, "stop the runtime probes")
	require.GreaterOrEqual(t, loopsAt, 0)
	require.Equal(t, loopsAt+1, probesAt, "the probes stop right after the loops that start them")

	require.NoError(t, runShutdownSteps(context.Background(), time.Second, application.shutdownSteps()[probesAt:probesAt+1]))
	require.Equal(t, 1, stopped)
}

// Rule: an application without an agent catalog still shuts down.
func TestShutdownWithoutRuntimeProbesStillRunsTheStep(t *testing.T) {
	application := &App{}
	steps := application.shutdownSteps()
	probesAt := indexOf(shutdownStepNames(steps), "stop the runtime probes")
	require.GreaterOrEqual(t, probesAt, 0)

	require.NoError(t, runShutdownSteps(context.Background(), time.Second, steps[probesAt:probesAt+1]))
}

func shutdownStepNames(steps []shutdownStep) []string {
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.name)
	}
	return names
}

func indexOf(values []string, want string) int {
	for index, value := range values {
		if value == want {
			return index
		}
	}
	return -1
}
