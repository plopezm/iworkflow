package guard_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// A denied directory is refused before the actor's root, an assignment or a grant can reach it, and nothing is asked: the
// data folder of the app is one, and it holds the tokens. It is refused even when the root holds it.
func TestDeniedDirectoryIsRefusedBeforeAnyOtherRule(t *testing.T) {
	base := realDir(t, t.TempDir())
	root := base
	data := filepath.Join(base, "iwf")
	mkdirs(t, data)
	writeFile(t, filepath.Join(data, "workspaces.db"))
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	extra := func(context.Context, string) ([]guard.ExtraRoot, error) {
		return []guard.ExtraRoot{{Path: data, Write: true}}, nil
	}
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(context.Context, string) (string, error) { return root, nil },
		Store:   store,
		Auditor: audit,
		Clock:   fixedClock{},
		Extra:   extra,
		Denied:  []string{data},
	})
	require.NoError(t, err)
	secret := filepath.Join(data, "workspaces.db")

	for _, action := range []guard.Action{guard.ActionRead, guard.ActionWrite, guard.ActionEdit} {
		err := g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: action, Target: secret})
		require.ErrorIs(t, err, guard.ErrDenied, "%s of the data folder", action)
		require.ErrorIs(t, err, guard.ErrProtected)
		assert.False(t, errors.Is(err, guard.ErrPermissionRequired), "%s is refused, not asked", action)
		assert.Equal(t, guard.OutcomeDenied, lastOutcome(t, audit))
	}
}

// A denied directory must be a clean absolute path: a relative one would not name the folder it means.
func TestNewGuardRefusesADeniedPathThatIsNotClean(t *testing.T) {
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	for _, dir := range []string{"iwf", "/data/../iwf", ""} {
		_, err := guard.NewGuard(guard.Config{
			Roots:   func(context.Context, string) (string, error) { return "/x", nil },
			Store:   store,
			Auditor: guard.NewMemoryAuditor(),
			Clock:   fixedClock{},
			Denied:  []string{dir},
		})
		assert.ErrorIs(t, err, guard.ErrInvalidConfig, "denied %q", dir)
	}
}
