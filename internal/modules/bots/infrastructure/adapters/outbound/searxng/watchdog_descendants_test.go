//go:build linux

package searxng

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// descendantsProbe imports the watchdog as a module, without running it, and prints descendants_of over the process table
// read from stdin: a JSON list of [pid, parent, creation time]. The script path and the root pid are the arguments.
const descendantsProbe = `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("watchdog", sys.argv[1])
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
table = {pid: (parent, created) for pid, parent, created in json.load(sys.stdin)}
print(json.dumps(module.descendants_of(table, int(sys.argv[2]))))
`

// requireWatchdogPython skips the test where python3 is not installed.
func requireWatchdogPython(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	return python
}

// descendantsOf runs the watchdog's descendants_of with real python3 over the given process table.
func descendantsOf(t *testing.T, python string, script string, table [][3]int64, root int64) []int64 {
	t.Helper()
	input, err := json.Marshal(table)
	require.NoError(t, err)
	command := exec.Command(python, "-I", "-c", descendantsProbe, script, strconv.FormatInt(root, 10))
	command.Env = childEnv()
	command.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	require.NoError(t, err, stderr.String())
	var found []int64
	require.NoError(t, json.Unmarshal(output, &found))
	return found
}

func TestDescendantsOfFollowsTheTreeOnly(t *testing.T) {
	python := requireWatchdogPython(t)
	script, err := writeWatchdog(t.TempDir())
	require.NoError(t, err)

	cases := map[string]struct {
		table [][3]int64
		root  int64
		want  []int64
	}{
		"children and grandchildren are found, a sibling is not": {
			table: [][3]int64{{1, 0, 100}, {2, 1, 110}, {3, 2, 120}, {4, 99, 130}},
			root:  1,
			want:  []int64{2, 3},
		},
		"a child created before its parent is a reused pid, and so are its children": {
			table: [][3]int64{{1, 0, 100}, {5, 1, 50}, {6, 5, 60}},
			root:  1,
			want:  nil,
		},
		"a child created in the same tick as its parent is kept": {
			table: [][3]int64{{1, 0, 100}, {2, 1, 100}},
			root:  1,
			want:  []int64{2},
		},
		"a child whose parent was left out of the table is not found": {
			table: [][3]int64{{1, 0, 100}, {7, 8, 120}},
			root:  1,
			want:  nil,
		},
		"a root that is not in the table has no descendants": {
			table: [][3]int64{{2, 1, 110}},
			root:  1,
			want:  nil,
		},
		"a cycle in the table does not loop": {
			table: [][3]int64{{1, 2, 100}, {2, 1, 110}},
			root:  1,
			want:  []int64{2},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			found := descendantsOf(t, python, script, tc.table, tc.root)
			if len(tc.want) == 0 {
				assert.Empty(t, found)
				return
			}
			assert.Equal(t, tc.want, found)
		})
	}
}

// linuxProcessTable reads pid, parent pid and start time of every process from /proc. The start time is in clock ticks since
// boot, which orders creations the way Windows creation times do.
func linuxProcessTable(t *testing.T) [][3]int64 {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	require.NoError(t, err)
	var table [][3]int64
	for _, entry := range entries {
		pid, err := strconv.ParseInt(entry.Name(), 10, 64)
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue // the process has exited
		}
		// The command name is in parentheses and may hold spaces; the fields after it start at the state (field 3).
		text := string(stat)
		fields := strings.Fields(text[strings.LastIndexByte(text, ')')+2:])
		if len(fields) < 20 {
			continue
		}
		parent, errParent := strconv.ParseInt(fields[1], 10, 64)
		start, errStart := strconv.ParseInt(fields[19], 10, 64)
		if errParent != nil || errStart != nil {
			continue
		}
		table = append(table, [3]int64{pid, parent, start})
	}
	return table
}

func TestDescendantsOfFindsTheRealTreeOfPython(t *testing.T) {
	python := requireWatchdogPython(t)
	script, err := writeWatchdog(t.TempDir())
	require.NoError(t, err)
	// A process started before the root is not its descendant, whatever its parent.
	sibling := exec.Command("sleep", "60")
	require.NoError(t, sibling.Start())
	t.Cleanup(func() { _ = sibling.Process.Kill(); _ = sibling.Wait() })

	// The root is a real python3 that starts a grandchild and reports its pid.
	root := exec.Command(python, "-I", "-c", "import subprocess, sys, time\n"+
		"grandchild = subprocess.Popen(['sleep', '60'])\n"+
		"print(grandchild.pid, flush=True)\n"+
		"time.sleep(60)\n")
	root.Env = childEnv()
	stdout, err := root.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, root.Start())
	t.Cleanup(func() { _ = root.Process.Kill(); _ = root.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	grandchild, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(int(grandchild), syscall.SIGKILL) })

	found := descendantsOf(t, python, script, linuxProcessTable(t), int64(root.Process.Pid))

	assert.Contains(t, found, grandchild, "the grandchild is found from the real process table")
	assert.NotContains(t, found, int64(sibling.Process.Pid), "a process started before the root is not a descendant")
	assert.NotContains(t, found, int64(root.Process.Pid), "the root is not its own descendant")
}
