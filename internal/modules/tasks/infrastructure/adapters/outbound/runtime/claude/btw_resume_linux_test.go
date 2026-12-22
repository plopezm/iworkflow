//go:build linux

package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The fork that Ask starts receives the session of the task, exactly as btwArgs builds it.
func TestBtwAskForksTheSessionOfTheTask(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	adapter := newForkAdapter(t, writeFakeClaude(t, "printf '%s\\n' \"$@\" > '"+argsFile+"'"))
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion("¿qué hay?")
	require.NoError(t, err)

	require.NoError(t, adapter.Ask(context.Background(), taskID, t.TempDir(), "3f2c9d1e-aa", question, func(models.BtwEvent) {}))

	raw, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	got := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	assert.Equal(t, btwArgs("3f2c9d1e-aa"), got)
	assert.Contains(t, got, "--resume=3f2c9d1e-aa")
}
