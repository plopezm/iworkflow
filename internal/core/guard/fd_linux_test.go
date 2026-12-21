//go:build linux

package guard_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func TestRunDoesNotLeakInheritedDescriptors(t *testing.T) {
	fx := newExecFixture(t)
	secret := filepath.Join(t.TempDir(), "outside.txt")
	require.NoError(t, os.WriteFile(secret, []byte("HOSTSECRET"), 0o600))
	fd, err := syscall.Open(secret, syscall.O_RDONLY, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Close(fd) })
	// A descriptor left inheritable by some other code of the process: the case a launcher or a plugin creates.
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0)
	require.Zero(t, errno)

	spec := command(fx.fixture, fmt.Sprintf("cat <&%d", fd))
	allowFromRun(t, fx, spec, guard.DecisionAllowOnce)
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.NotContains(t, res.Stdout, "HOSTSECRET", "descriptors above 2 must not reach the command")
}
