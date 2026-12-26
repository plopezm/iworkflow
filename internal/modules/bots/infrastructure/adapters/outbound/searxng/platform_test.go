package searxng

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVenvPythonFollowsTheOS(t *testing.T) {
	assert.Equal(t, filepath.Join("venv", "bin", "python"), venvPythonPath("linux", "venv"))
	assert.Equal(t, filepath.Join("venv", "bin", "python"), venvPythonPath("darwin", "venv"))
	assert.Equal(t, filepath.Join("venv", "Scripts", "python.exe"), venvPythonPath("windows", "venv"))
}

func TestPythonCandidatesFollowTheOS(t *testing.T) {
	assert.Equal(t, []string{"python3", "python3.14", "python3.13", "python3.12", "python3.11", "python3.10"}, pythonCandidates("linux"))
	assert.Equal(t, []string{"python3", "python3.14", "python3.13", "python3.12", "python3.11", "python3.10"}, pythonCandidates("darwin"))
	assert.Equal(t, []string{"python3", "python", "py"}, pythonCandidates("windows"))
}

func TestChildEnvPassesWhatWindowsNeeds(t *testing.T) {
	want := map[string]string{
		"SystemRoot":   `C:\Windows`,
		"TEMP":         `C:\Users\me\AppData\Local\Temp`,
		"TMP":          `C:\Users\me\AppData\Local\Temp`,
		"APPDATA":      `C:\Users\me\AppData\Roaming`,
		"LOCALAPPDATA": `C:\Users\me\AppData\Local`,
		"USERPROFILE":  `C:\Users\me`,
		"PATHEXT":      ".COM;.EXE;.BAT",
		"ComSpec":      `C:\Windows\system32\cmd.exe`,
	}
	for name, value := range want {
		t.Setenv(name, value)
	}

	env := childEnv()

	for name, value := range want {
		assert.Contains(t, env, name+"="+value)
	}
}

// lockedRequirement is one line of the lock with the hashes that follow it.
type lockedRequirement struct {
	spec   string
	hashes []string
}

// parseLock reads the lock the way pip does: a requirement starts at column 0, its --hash options follow on indented
// continuation lines, and comment lines are skipped.
func parseLock(text string) []lockedRequirement {
	var requirements []lockedRequirement
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), `\`))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if raw[0] != ' ' && raw[0] != '\t' {
			spec, _, _ := strings.Cut(line, ";")
			requirements = append(requirements, lockedRequirement{spec: strings.TrimSpace(spec)})
			continue
		}
		if last := len(requirements) - 1; last >= 0 && strings.HasPrefix(line, "--hash=") {
			requirements[last].hashes = append(requirements[last].hashes, strings.TrimPrefix(line, "--hash="))
		}
	}
	return requirements
}

func TestLockPinsEveryRequirementWithHashes(t *testing.T) {
	requirements := parseLock(string(requirementsLock))

	require.Greater(t, len(requirements), 30, "the lock holds the transitive dependencies, not only the pins")
	for _, requirement := range requirements {
		assert.Regexp(t, `^[A-Za-z0-9._-]+==[A-Za-z0-9.!+_-]+$`, requirement.spec, "every requirement is pinned with ==")
		require.NotEmpty(t, requirement.hashes, "%s has no hash", requirement.spec)
		for _, hash := range requirement.hashes {
			assert.Regexp(t, `^sha256:[0-9a-f]{64}$`, hash, requirement.spec)
		}
	}
}

func TestLockPinsTheReleaseRequirements(t *testing.T) {
	pinned := map[string]bool{}
	for _, requirement := range parseLock(string(requirementsLock)) {
		pinned[requirement.spec] = true
	}

	for _, want := range []string{"flask==3.1.3", "jinja2==3.1.6", "lxml==6.2.1", "pyyaml==6.0.5", "valkey==6.1.1", "whitenoise==6.12.0"} {
		assert.True(t, pinned[want], "%s is in the lock", want)
	}
}
