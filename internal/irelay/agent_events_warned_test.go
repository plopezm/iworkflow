package irelay

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The warnings of the events files are keyed by file name and kept until that name is gone from the folder. A file that is
// pruned, or that was never read because it could not be opened, leaves no entry behind once it is gone, so the map does not
// grow with every task the node has ever run.
func TestAgentEventsWarnedMapDoesNotGrowAfterFilesArePrunedOrNeverOpened(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode, so the file cannot stay unreadable")
	}
	dir := t.TempDir()
	producer := NewAgentEventProducer(dir, NewEventHub(silentLogger()), silentLogger())
	longAgo := time.Now().Add(-(8 * 24 * time.Hour))

	for k := range 50 {
		file := filepath.Join(dir, EventsFileName(fmt.Sprintf("ws/task-%d", k)))
		require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
		require.NoError(t, os.Chmod(file, 0o000))
		// Unreadable and never opened: the scan warns about it, and it is not in the read state.
		require.NoError(t, producer.Scan())
		if k == 0 {
			require.Len(t, producer.warned, 1, "the scan warned about the unreadable file, so the test is not vacuous")
		}
		// The task ends long ago: the next scan prunes the file.
		require.NoError(t, os.Chmod(file, 0o600))
		require.NoError(t, os.Chtimes(file, longAgo, longAgo))
		require.NoError(t, producer.Scan())
		_, err := os.Stat(file)
		require.ErrorIs(t, err, os.ErrNotExist, "the file was pruned")
	}

	assert.Empty(t, producer.warned, "no warning outlives the file it names")
}
