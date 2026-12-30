package agent_settings_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/agent_settings/infrastructure/di"
)

// newModuleOn wires the module on db, with pi at piBin. The other runtimes have no executable.
func newModuleOn(t *testing.T, db *sql.DB, piBin string) *di.Module {
	t.Helper()
	module := di.NewModule(di.Dependencies{DB: db, PiBin: piBin, GentlePiConfigHome: t.TempDir()})
	t.Cleanup(module.StopRuntimeProbes)
	return module
}

// gatedLoginShell makes every probe wait in the login shell until the returned release is called, so no probe answer can
// arrive before the test has looked at the list. The shell then runs the probe as usual.
func gatedLoginShell(t *testing.T) (release func()) {
	t.Helper()
	dir := t.TempDir()
	gate := filepath.Join(dir, "release")
	shell := filepath.Join(dir, "gated-shell")
	script := "#!/bin/sh\nwhile [ ! -f '" + gate + "' ]; do sleep 0.01; done\nexec /bin/sh \"$@\"\n"
	require.NoError(t, os.WriteFile(shell, []byte(script), 0o700))
	t.Setenv("SHELL", shell)
	return func() { require.NoError(t, os.WriteFile(gate, nil, 0o600)) }
}

// Spec model-catalog-snapshot (not installed, accepted behaviour): a stale snapshot of a runtime uninstalled between sessions
// is restored, so it is listed after a restart, only until its probe reports it missing. The restore does not wait for that
// probe, and nothing deletes the snapshot.
func TestAStaleSnapshotOfAnUninstalledRuntimeIsListedOnlyUntilItsProbeReportsIt(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	require.NoError(t, persistence.NewModelSnapshotRepositoryAdapter(db).SaveSuccess(ctx, models.RuntimePi, "/no/existe-pi", []models.ModelRef{{Provider: "a", Model: "m1"}}, time.Now()))
	release := gatedLoginShell(t)

	restarted := newModuleOn(t, db, "/no/existe-pi")
	restarted.WarmRuntimes(ctx)
	require.Equal(t, []models.AgentRuntime{models.RuntimePi}, restarted.ListRuntimes.Execute(ctx), "the stale snapshot is listed while its probe is held")

	// The probe now runs the real login shell: the executable is gone, so the answer becomes missing and the runtime drops
	// out of the list.
	release()
	require.Eventually(t, func() bool {
		return len(restarted.ListRuntimes.Execute(ctx)) == 0
	}, 10*time.Second, 10*time.Millisecond, "the runtime is not listed once its probe reports it missing")
}

// Spec model-catalog-snapshot (restore): a runtime with a snapshot is restored at once. WarmRuntimes restores it before
// warming, so it is listed without waiting for its probe, which here never ends (the login shell sleeps).
func TestWarmRuntimesListsARestoredRuntimeWithoutWaitingForItsProbe(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	require.NoError(t, persistence.NewModelSnapshotRepositoryAdapter(db).SaveSuccess(ctx, models.RuntimePi, "pi", []models.ModelRef{{Provider: "a", Model: "m1"}}, time.Now()))
	// A login shell that never finishes: a probe that the warm-up waited for would block until its five-second bound.
	shell := filepath.Join(t.TempDir(), "slow-shell")
	require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700))
	t.Setenv("SHELL", shell)
	module := newModuleOn(t, db, "pi")

	started := time.Now()
	module.WarmRuntimes(ctx)
	listed := module.ListRuntimes.Execute(ctx)
	elapsed := time.Since(started)

	require.Equal(t, []models.AgentRuntime{models.RuntimePi}, listed, "the restored runtime is listed")
	require.Less(t, elapsed, 3*time.Second, "the warm-up does not wait for the probe of a restored runtime")
}
