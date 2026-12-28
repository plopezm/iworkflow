//go:build unix

package codex

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/env"
)

// The fork's login shell reads the profile of the user, which may export a CODEX_HOME: the lookup reports the one the profile
// exports. The host's CODEX_HOME is not passed to the fork, so it is not reported.
func TestLoginCodexHomeIsTheOneTheProfileExports(t *testing.T) {
	userHome, codexHome := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(userHome, ".profile"), []byte("export CODEX_HOME="+codexHome+"\n"), 0o600))

	got, err := loginCodexHome([]env.Var{{Key: "HOME", Value: userHome}})

	require.NoError(t, err)
	assert.Equal(t, codexHome, got)
}

func TestLoginCodexHomeIsEmptyWhenTheShellSetsNone(t *testing.T) {
	got, err := loginCodexHome([]env.Var{{Key: "HOME", Value: t.TempDir()}})

	require.NoError(t, err)
	assert.Empty(t, got)
}
