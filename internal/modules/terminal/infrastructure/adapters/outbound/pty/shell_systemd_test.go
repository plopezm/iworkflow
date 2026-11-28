//go:build linux

package pty

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	systemdMemoryMaxBytes = 512 * 1024 * 1024
)

// requireUserManager skips the test where the scope cannot be created: no systemd-run, or no reachable user manager
// (containers, WSL, SSH without lingering).
func requireUserManager(t *testing.T) {
	t.Helper()
	if !systemdRunAvailable() {
		t.Skip("systemd-run is not on PATH")
	}
	out, _ := exec.Command("systemctl", "--user", "is-system-running").Output() //nolint:noctx,gosec // fixed arguments; the exit status is irrelevant, only the state printed
	switch strings.TrimSpace(string(out)) {
	case "running", "degraded":
	default:
		t.Skipf("no reachable systemd user manager (state %q)", strings.TrimSpace(string(out)))
	}
}

// probeScript prints the cgroup the program runs in and, while it still runs, the memory limit of that cgroup.
const probeScript = `#!/bin/sh
path=$(sed -n 's/^0:://p' /proc/self/cgroup)
echo "$path"
cat "/sys/fs/cgroup$path/memory.max"
`

// TestSystemdLimitsReachTheCgroupOfARealLaunch runs a program through commandFor with a memory limit and checks, from
// inside the program, that the cgroup the kernel put it in carries the limit. It is the only test that runs the real
// systemd-run: the others check the arguments only.
func TestSystemdLimitsReachTheCgroupOfARealLaunch(t *testing.T) {
	requireUserManager(t)
	dir := t.TempDir()
	probe := filepath.Join(dir, "probe.sh")
	require.NoError(t, os.WriteFile(probe, []byte(probeScript), 0o700)) //nolint:gosec // a test script that must be executable

	cmd := commandFor([]string{probe}, nil, dir, []string{"MemoryMax=512M"})
	out, err := cmd.Output()
	require.NoError(t, err, "the launch through systemd-run must run the program")

	lines := strings.Fields(string(out))
	require.Len(t, lines, 2, "cgroup path and memory limit expected, got %q", out)
	require.Contains(t, lines[0], ".scope", "the program must run inside a transient scope")
	if lines[1] == "max" {
		t.Skip("the memory controller is not delegated to the user manager on this host")
	}
	require.Equal(t, strconv.Itoa(systemdMemoryMaxBytes), lines[1])
}
