package guard_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// allowNetworkOnce runs spec, which must ask for the network, and grants it once.
func allowNetworkOnce(t *testing.T, fx execFixture, spec guard.Spec) {
	t.Helper()
	_, err := fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired)
	require.NoError(t, fx.g.Resolve(context.Background(), pendingIDOf(t, err), guard.DecisionAllowOnce, "pablo"))
}

func TestSandboxedNetworkNeedsItsOwnGrant(t *testing.T) {
	sb := identitySandbox()
	fx := newExecFixture(t, sb)
	marker := filepath.Join(fx.root, "marker")
	spec := guard.Spec{Actor: "bot1", Root: fx.root, Command: "touch " + marker, AllowNetwork: true}

	_, runErr := fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, runErr, guard.ErrPermissionRequired)
	require.NoFileExists(t, marker, "without the network grant the command never runs")
	_, found, err := fx.store.Pending(context.Background(), "bot1", guard.ActionNet, spec.Command)
	require.NoError(t, err)
	require.True(t, found, "the request is for the network, not for the command")

	require.NoError(t, fx.g.Resolve(context.Background(), pendingIDOf(t, runErr), guard.DecisionAllowOnce, "pablo"))
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.Sandboxed)
	require.FileExists(t, marker)
	confs := sb.confinements()
	require.True(t, confs[len(confs)-1].AllowNetwork, "the granted network reaches the sandbox")

	_, err = fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "a one-time network grant is spent")
}

func TestArgvGrantDoesNotCoverTheSameTextAsAShellCommand(t *testing.T) {
	fx := newExecFixture(t)
	marker := filepath.Join(fx.root, "pwn")
	argv := guard.Spec{Actor: "bot1", Root: fx.root, Argv: []string{"/bin/echo", "$(touch " + marker + ")"}}
	allowFromRun(t, fx, argv, guard.DecisionAllowAlways)

	shell := guard.Spec{Actor: "bot1", Root: fx.root, Command: `"/bin/echo" "$(touch ` + marker + `)"`}
	_, err := fx.exec.Run(context.Background(), shell)
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "the same text typed as a shell command is another request")
	require.NoFileExists(t, marker)
}
