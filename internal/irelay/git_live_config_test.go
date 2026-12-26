package irelay

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// The node's diffs are fixed format whatever the user's git configuration says: the master shows them as they are, so a
// colour code, an external diff or a disabled rename would reach the bot's review.
func TestLiveDiffIsFixedFormatWhateverTheUserConfigSays(t *testing.T) {
	node, _, folder := liveWorktree(t)
	gitRun(t, folder, "mv", "app/main.txt", "app/renamed.txt")
	gitRun(t, folder, "commit", "-qm", "rename the main file")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "fresh.txt"), []byte("fresh\n"), 0o600))
	cache := node.cache("proj")
	for _, kv := range [][2]string{
		{"color.ui", "always"},
		{"color.diff", "always"},
		{"diff.external", "echo EXTERNAL-DIFF"},
		{"diff.renames", "false"},
		{"diff.noprefix", "true"},
		{"diff.mnemonicprefix", "true"},
	} {
		gitRun(t, cache, "config", kv[0], kv[1])
	}

	for mode, result := range map[string]relayproto.WorktreeDiffResult{
		"live":      diffOf(t, node, livePath, relayproto.DiffLive),
		"committed": diffOf(t, node, livePath, relayproto.DiffCommitted),
	} {
		assert.NotContains(t, result.Patch, "\x1b[", "%s: no colour codes", mode)
		assert.NotContains(t, result.Stat, "\x1b[", "%s: no colour codes in the stat", mode)
		assert.NotContains(t, result.Patch, "EXTERNAL-DIFF", "%s: no external diff", mode)
		for _, line := range strings.Split(result.Patch, "\n") {
			if strings.HasPrefix(line, "diff --git ") {
				assert.True(t, strings.HasPrefix(line, "diff --git a/"), "%s: plain header, got %q", mode, line)
			}
		}
		assert.Contains(t, result.Patch, "diff --git a/app/main.txt b/app/renamed.txt", "%s: the rename is one file", mode)
		assert.Contains(t, result.Stat, "=>", "%s: the stat shows the rename", mode)
	}
	live := diffOf(t, node, livePath, relayproto.DiffLive)
	assert.Contains(t, live.Patch, "diff --git a/fresh.txt b/fresh.txt", "the new file is plain too")
}
