package di

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
)

// The data folder is denied to the bot's guard and to the knowledge guard alike: a path outside the bot's directory asks the
// user, but a path in the data folder is refused without asking, and so is a path in it reached through the bot's directory.
func TestDataFolderIsDeniedToBothGuardsWithoutAsking(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(base, "bot")
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	secret := filepath.Join(dataDir, "workspaces.db")
	require.NoError(t, os.WriteFile(secret, []byte("TOKEN=x"), 0o600))
	roots := func(context.Context, string) (string, error) { return root, nil }
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: secret}

	botGuard, auditor, store, err := newGuard(handle, roots, nil, dataDir)
	require.NoError(t, err)
	err = botGuard.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrDenied)
	assert.False(t, errors.Is(err, guard.ErrPermissionRequired), "the data folder is refused, not asked: %v", err)

	ingest, err := newIngestGuard(store, roots, nil, auditor, dataDir)
	require.NoError(t, err)
	err = ingest.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrDenied)

	through := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(root, "..", "iwf", "workspaces.db")}
	require.ErrorIs(t, botGuard.Authorize(ctx, through), guard.ErrDenied)
}
