package irelay

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// endlessStatus is git status output that never ends: it counts the bytes the scan takes from it.
type endlessStatus struct {
	read int
}

func (e *endlessStatus) Read(p []byte) (int, error) {
	entry := []byte("?? file.txt\x00")
	n := 0
	for n+len(entry) <= len(p) {
		n += copy(p[n:], entry)
	}
	e.read += n
	return n, nil
}

// The scan of git status stops once it has the limit of changes: it never reads the rest of the output, so a worktree with
// a huge status costs the node a bounded read, and the caller learns that there is more.
func TestScanWorktreeStatusStopsReadingAtItsLimit(t *testing.T) {
	t.Parallel()
	source := &endlessStatus{}

	changes, truncated, err := scanWorktreeStatus(source, 3)

	require.NoError(t, err)
	assert.Len(t, changes, 3)
	assert.True(t, truncated, "the output had more changes than the limit")
	assert.LessOrEqual(t, source.read, 64<<10, "the scan read far past its limit")
}

// Exactly the limit of changes is not truncated: the scan only reports a truncation when it sees one more change.
func TestScanWorktreeStatusAtTheLimitIsNotTruncated(t *testing.T) {
	t.Parallel()
	output := strings.Repeat("?? a.txt\x00", 3)

	changes, truncated, err := scanWorktreeStatus(strings.NewReader(output), 3)

	require.NoError(t, err)
	assert.Len(t, changes, 3)
	assert.False(t, truncated)
}

// A rename that is cut by the limit still counts as one change and keeps the new path.
func TestScanWorktreeStatusCountsARenameOnce(t *testing.T) {
	t.Parallel()
	output := "R  new.txt\x00old.txt\x00?? x.txt\x00"

	changes, truncated, err := scanWorktreeStatus(strings.NewReader(output), 1)

	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "new.txt", changes[0].Path)
	assert.True(t, truncated)
}

// parseStatusOf reads a complete git status output: the output must hold no more changes than the listing cap.
func parseStatusOf(t *testing.T, output string) []relayproto.WorktreeChange {
	t.Helper()
	changes, truncated, err := scanWorktreeStatus(strings.NewReader(output), relayproto.MaxWorktreeFiles)
	require.NoError(t, err)
	require.False(t, truncated)
	return changes
}
