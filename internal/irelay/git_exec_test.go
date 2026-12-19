package irelay

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cases mirror tasks/domain/models TestIsTaskBranchRecognizesIwfAndLegacyBranches: the node and the master must
// agree on which branches are task branches.
func TestIsTaskBranchMirrorsTheMaster(t *testing.T) {
	assert.True(t, isTaskBranch("iwf/x"))
	assert.True(t, isTaskBranch("pi/x"), "legacy branches are still recognized")
	assert.False(t, isTaskBranch("pix"))
	assert.False(t, isTaskBranch("main"))
	assert.False(t, isTaskBranch(""))
}

func TestValidateRepoKeyAcceptsOnlyASafeAlphabet(t *testing.T) {
	tests := []struct {
		name string
		key  string
		ok   bool
	}{
		{name: "plain", key: "proj", ok: true},
		{name: "dots dashes and underscores", key: "a.b-c_d", ok: true},
		{name: "digits first", key: "1st", ok: true},
		{name: "empty", key: "", ok: false},
		{name: "leading dot", key: ".hidden", ok: false},
		{name: "traversal", key: "../x", ok: false},
		{name: "double dot inside", key: "a..b", ok: false},
		{name: "separator", key: "a/b", ok: false},
		{name: "backslash", key: `a\b`, ok: false},
		{name: "space", key: "a b", ok: false},
		{name: "too long", key: strings.Repeat("a", 129), ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRepoKey(tt.key)

			if tt.ok {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
		})
	}
}

func TestTransferredRefKeepsTheMastersRefNameUnderTheRepoNamespace(t *testing.T) {
	assert.Equal(t, "refs/relay/proj/heads/main", transferredRef("proj", "refs/heads/main"))
	assert.Equal(t, "refs/relay/proj/remotes/origin/main", transferredRef("proj", "refs/remotes/origin/main"))
}

func TestGitEnvironmentDropsGitVariablesAndNeverPrompts(t *testing.T) {
	t.Setenv("GIT_DIR", "/elsewhere")
	t.Setenv("GIT_ASKPASS", "/bin/askpass")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")

	env := gitEnv()

	for _, kv := range env {
		assert.False(t, strings.HasPrefix(strings.ToUpper(kv), "GIT_DIR="), kv)
		assert.False(t, strings.HasPrefix(strings.ToUpper(kv), "GIT_ASKPASS="), kv)
		assert.False(t, strings.HasPrefix(strings.ToUpper(kv), "GIT_CONFIG_GLOBAL="), kv)
	}
	assert.Contains(t, env, "GIT_TERMINAL_PROMPT=0")
	assert.Contains(t, env, "LC_ALL=C")
}
