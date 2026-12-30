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

// Spec model-catalog-snapshot (not installed): a runtime found missing by the refresh loses its snapshot, so the next
// session, which restores the runtimes from their snapshots, does not list it.
func TestARuntimeUninstalledBetweenSessionsIsNotListedAfterARestart(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	snapshots := persistence.NewModelSnapshotRepositoryAdapter(db)
	require.NoError(t, snapshots.SaveSuccess(ctx, models.RuntimePi, "/no/existe-pi", []models.ModelRef{{Provider: "a", Model: "m1"}}, time.Now()))

	// The refresh of this session probes pi with the real login shell: the executable is gone.
	newModuleOn(t, db, "/no/existe-pi").RefreshModelCatalog.Execute(ctx)

	_, found, err := snapshots.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	require.False(t, found, "the snapshot of the runtime that is gone is deleted")

	restarted := newModuleOn(t, db, "/no/existe-pi")
	restarted.WarmRuntimes(ctx)
	require.Empty(t, restarted.ListRuntimes.Execute(ctx), "a restart does not list the runtime that is gone")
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
