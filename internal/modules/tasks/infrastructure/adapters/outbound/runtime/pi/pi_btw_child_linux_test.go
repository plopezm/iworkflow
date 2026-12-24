//go:build linux

package pi

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A fork that exits normally can leave a process of its group, such as a background job. That process holds the stdout of
// the answer, so it is killed with the group before the fork is reaped: nothing the fork started outlives its answer.
func TestBtwForkLeavesNoChildAfterANormalExit(t *testing.T) {
	program := writeFakePi(t, `dir=$(dirname "$0")
printf '%s\n' '{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hola"}}'
sleep 300 &
echo $! > "$dir/child"
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","usage":{"input":2,"output":3}}}'`)
	adapter := newForkTestAdapter(t, program)

	events, err := askCollect(t, adapter, t.TempDir(), sessionFileOf(t, sessionWithModel), "¿qué?")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("Hola"), models.NewBtwDone(5)}, events)
	child := readPid(t, filepath.Join(filepath.Dir(program), "child"))
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	assert.Eventually(t, func() bool { return !processRunning(child) }, btwTestWait, 50*time.Millisecond,
		"the child the fork left in its group is killed with it")
}

func readPid(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	require.NoError(t, err)
	return pid
}

// processRunning reports whether pid is alive. A zombie has exited, so it is not running.
func processRunning(pid int) bool {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	closing := bytes.LastIndexByte(raw, ')')
	if closing < 0 {
		return true
	}
	fields := strings.Fields(string(raw[closing+1:]))
	return len(fields) == 0 || fields[0] != "Z"
}
