package irelay

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An override is available only when it names an executable file: a file without the execute bit would fail at the
// launch, so the capability route must not offer it.
func TestAvailableRejectsAnOverrideWithoutTheExecuteBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows has no execute bit: a regular file is what an override can name there")
	}
	path := filepath.Join(t.TempDir(), "agent")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	programs, err := NewPrograms(map[string]string{"agent": path})
	require.NoError(t, err)

	assert.False(t, programs.Available("agent"))
}

// An executable override is available, and a directory is not.
func TestAvailableAcceptsAnExecutableOverrideOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "agent")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o755))
	programs, err := NewPrograms(map[string]string{"agent": file, "folder": dir})
	require.NoError(t, err)

	assert.True(t, programs.Available("agent"))
	assert.False(t, programs.Available("folder"))
}

// The overrides that cannot run are named, so the startup can warn about them.
func TestUnusableNamesTheOverridesThatCannotRun(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	programs, err := NewPrograms(map[string]string{"pi": missing})
	require.NoError(t, err)

	assert.Equal(t, []string{"pi"}, programs.Unusable())
}

// A name with a space is refused: "claude =/path" would otherwise be stored under a name no program has.
func TestNewProgramsRefusesANameWithASpace(t *testing.T) {
	_, err := NewPrograms(map[string]string{"claude ": "/opt/claude"})

	require.Error(t, err)
}
