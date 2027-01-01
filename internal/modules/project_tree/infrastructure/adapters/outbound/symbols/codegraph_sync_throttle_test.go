package symbols

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// fakeCodegraph writes a codegraph stand-in that logs each sync to logPath. syncExit is the exit status of a sync; a query
// answers an empty list. It returns the path of the executable.
func fakeCodegraph(t *testing.T, logPath string, syncExit int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake codegraph is a shell script")
	}
	script := "#!/bin/sh\n" +
		"if [ \"$2\" = sync ]; then echo sync >> '" + logPath + "'; exit " + strconv.Itoa(syncExit) + "; fi\n" +
		"if [ \"$2\" = query ]; then echo '[]'; exit 0; fi\n" +
		"exit 1\n"
	bin := filepath.Join(t.TempDir(), "codegraph")
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o700)) //nolint:gosec // a test stand-in must be executable
	return bin
}

// syncCount is how many syncs the fake codegraph logged.
func syncCount(t *testing.T, logPath string) int {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return strings.Count(string(data), "sync")
}

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func codegraphRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".codegraph"), 0o700))
	return root
}

func TestCodegraphSearchSyncsARootOnceWithinTheInterval(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "sync.log")
	clock := &fakeClock{now: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	searcher := NewSearcher(Config{CodegraphBinary: fakeCodegraph(t, logPath, 0), Now: clock.Now})
	root := codegraphRoot(t)
	query := mustQuery(t, "main")

	for range 3 {
		_, err := searcher.Search(t.Context(), root, query)
		require.NoError(t, err)
	}
	assert.Equal(t, 1, syncCount(t, logPath), "searches within the interval must reuse the last sync")

	clock.Advance(codegraphSyncInterval)
	_, err := searcher.Search(t.Context(), root, query)
	require.NoError(t, err)
	assert.Equal(t, 2, syncCount(t, logPath), "a search after the interval syncs the root again")
}

func TestCodegraphSearchNeverRunsConcurrentSyncsOfOneRoot(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "sync.log")
	clock := &fakeClock{now: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	searcher := NewSearcher(Config{CodegraphBinary: fakeCodegraph(t, logPath, 0), Now: clock.Now})
	root := codegraphRoot(t)
	query := mustQuery(t, "main")

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = searcher.Search(t.Context(), root, query) //nolint:errcheck // the answer is checked by the sync count
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, syncCount(t, logPath), "concurrent searches of one root must share one sync")
}

func TestCodegraphSearchReusesAFailedSyncWithinTheIntervalAndFallsBack(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "sync.log")
	clock := &fakeClock{now: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	searcher := NewSearcher(Config{CodegraphBinary: fakeCodegraph(t, logPath, 1), Now: clock.Now})
	root := codegraphRoot(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc Main() {}\n"), 0o600))

	_, err := searcher.Search(t.Context(), root, mustQuery(t, "Main"))
	require.NoError(t, err)
	_, err = searcher.Search(t.Context(), root, mustQuery(t, "Main"))
	require.NoError(t, err)
	assert.Equal(t, 1, syncCount(t, logPath), "a failed sync is not retried on every search")
}

func mustQuery(t *testing.T, text string) models.SymbolQuery {
	t.Helper()
	query, err := models.NewSymbolQuery(text, 10)
	require.NoError(t, err)
	return query
}
