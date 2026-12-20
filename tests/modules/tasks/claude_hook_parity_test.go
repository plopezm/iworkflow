package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/irelay"
	terminalruntime "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/terminal"
)

// The hooks a node installs for Claude are the ones the master's side channel listens to: a node that hooked another
// event would report a lifecycle the master never translates, and the other way round.
func TestNodeAndMasterListenToTheSameClaudeHooks(t *testing.T) {
	t.Parallel()
	assert.Equal(t, terminalruntime.ClaudeHookEventNames(), irelay.ClaudeHookEventNames())
}
