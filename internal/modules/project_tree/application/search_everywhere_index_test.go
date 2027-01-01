package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// scriptedFileSearch lists each root with listing, or fails with err. When release is set, every
// listing announces itself on started and waits for release, so a test can observe a build in progress.
type scriptedFileSearch struct {
	mu      sync.Mutex
	listing map[string][]string
	err     error
	calls   map[string]int
	started chan string
	release chan struct{}
}

func (f *scriptedFileSearch) Files(_ context.Context, root string) ([]string, error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = make(map[string]int)
	}
	f.calls[root]++
	f.mu.Unlock()
	if f.release != nil {
		f.started <- root
		<-f.release
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.listing[root], nil
}

func (f *scriptedFileSearch) callsFor(root string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[root]
}

// indexClock is a time source the test moves by hand.
type indexClock struct{ now time.Time }

func (c *indexClock) Now() time.Time { return c.now }

func TestFileIndexReusesTheListingWithinTheTTL(t *testing.T) {
	search := &scriptedFileSearch{listing: map[string][]string{"/r": {"a.go"}}}
	now := &indexClock{now: time.Unix(1000, 0)}
	index := newFileIndex(search, 5*time.Second, now.Now)

	first, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)
	now.now = now.now.Add(4 * time.Second)
	second, err := index.snapshot(context.Background(), "/r")

	require.NoError(t, err)
	require.Equal(t, []string{"a.go"}, first.Files)
	require.Equal(t, []string{"a.go"}, second.Files)
	require.False(t, second.Indexing)
	require.Equal(t, 1, search.callsFor("/r"))
}

func TestFileIndexListsAgainOnceTheTTLPasses(t *testing.T) {
	search := &scriptedFileSearch{listing: map[string][]string{"/r": {"a.go"}}}
	now := &indexClock{now: time.Unix(1000, 0)}
	index := newFileIndex(search, 5*time.Second, now.Now)

	_, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)
	now.now = now.now.Add(5 * time.Second)
	_, err = index.snapshot(context.Background(), "/r")

	require.NoError(t, err)
	require.Equal(t, 2, search.callsFor("/r"))
}

func TestFileIndexKeepsRootsApart(t *testing.T) {
	search := &scriptedFileSearch{listing: map[string][]string{"/one": {"a.go"}, "/two": {"b.go"}}}
	index := newFileIndex(search, time.Minute, time.Now)

	one, err := index.snapshot(context.Background(), "/one")
	require.NoError(t, err)
	two, err := index.snapshot(context.Background(), "/two")

	require.NoError(t, err)
	require.Equal(t, []string{"a.go"}, one.Files)
	require.Equal(t, []string{"b.go"}, two.Files)
	require.Equal(t, 1, search.callsFor("/one"))
	require.Equal(t, 1, search.callsFor("/two"))
}

func TestFileIndexReportsIndexingWhileABuildIsRunning(t *testing.T) {
	search := &scriptedFileSearch{
		listing: map[string][]string{"/r": {"a.go"}},
		started: make(chan string, 4),
		release: make(chan struct{}),
	}
	index := newFileIndex(search, time.Minute, time.Now)
	type outcome struct {
		snap indexSnapshot
		err  error
	}
	building := make(chan outcome, 1)
	go func() {
		snap, err := index.snapshot(context.Background(), "/r")
		building <- outcome{snap: snap, err: err}
	}()
	<-search.started

	during, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)
	require.True(t, during.Indexing)
	require.Empty(t, during.Files)
	require.Equal(t, 1, search.callsFor("/r"), "a second caller must not start another build")

	close(search.release)
	done := <-building
	require.NoError(t, done.err)
	require.False(t, done.snap.Indexing)
	require.Equal(t, []string{"a.go"}, done.snap.Files)
}

func TestFileIndexServesTheStaleListingWhileRefreshing(t *testing.T) {
	search := &scriptedFileSearch{
		listing: map[string][]string{"/r": {"old.go"}},
		started: make(chan string, 4),
	}
	now := &indexClock{now: time.Unix(1000, 0)}
	index := newFileIndex(search, time.Second, now.Now)
	_, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)

	search.listing["/r"] = []string{"new.go"}
	search.release = make(chan struct{})
	now.now = now.now.Add(2 * time.Second)
	type outcome struct {
		snap indexSnapshot
		err  error
	}
	refreshing := make(chan outcome, 1)
	go func() {
		snap, refreshErr := index.snapshot(context.Background(), "/r")
		refreshing <- outcome{snap: snap, err: refreshErr}
	}()
	<-search.started

	during, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)
	require.True(t, during.Indexing)
	require.Equal(t, []string{"old.go"}, during.Files)

	close(search.release)
	done := <-refreshing
	require.NoError(t, done.err)
	require.Equal(t, []string{"new.go"}, done.snap.Files)
}

func TestFileIndexDoesNotCacheErrors(t *testing.T) {
	search := &scriptedFileSearch{err: errors.New("git exploded"), listing: map[string][]string{"/r": {"a.go"}}}
	index := newFileIndex(search, time.Minute, time.Now)

	_, err := index.snapshot(context.Background(), "/r")
	require.Error(t, err)

	search.err = nil
	recovered, err := index.snapshot(context.Background(), "/r")
	require.NoError(t, err)
	require.False(t, recovered.Indexing, "a failed build must not leave the root marked as indexing")
	require.Equal(t, []string{"a.go"}, recovered.Files)
	require.Equal(t, 2, search.callsFor("/r"))
}
