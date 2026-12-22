package claude

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A stored session is resumed exactly, with --fork-session so the main conversation is never written.
func TestBtwArgsResumeTheTaskSessionAndForkIt(t *testing.T) {
	args := btwArgs("3f2c9d1e-aa")

	assert.Contains(t, args, "--resume=3f2c9d1e-aa")
	assert.Contains(t, args, "--fork-session")
	assert.NotContains(t, args, "--continue", "the fork must not continue the latest session of the folder")
}

// Without a stored session the fork keeps the previous behaviour: it continues the latest session of the folder.
func TestBtwArgsContinueTheFolderWhenNoSessionIsStored(t *testing.T) {
	args := btwArgs("")

	assert.Contains(t, args, "--continue")
	for _, arg := range args {
		assert.False(t, strings.HasPrefix(arg, "--resume"), "no resume without a session: %q", arg)
	}
}

// A value that is not a session id never reaches the command line as a flag or as part of one.
func TestBtwArgsContinueTheFolderForAValueThatIsNotASessionID(t *testing.T) {
	for _, id := range []string{"-p", "--settings", "a b", "x,y", "a/b", "..", "id\n"} {
		args := btwArgs(id)

		require.Contains(t, args, "--continue", "%q", id)
		for _, arg := range args {
			assert.False(t, strings.HasPrefix(arg, "--resume"), "%q: %q", id, arg)
		}
	}
}
