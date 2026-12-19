package irelay

import (
	"context"
	"fmt"
	"sync"
)

// repoLocks serializes git work per repo key: one cache repository runs one request at a time, so its refs never race,
// and different repositories never wait for each other. The zero value is ready to use.
type repoLocks struct {
	mu      sync.Mutex
	entries map[string]*repoLock
}

// repoLock is the turn of one repo key. users counts the holders and the waiters, so an idle entry can be dropped.
type repoLock struct {
	turn  chan struct{}
	users int
}

// acquire waits for the turn of key and returns the function that gives it back. A wait that ctx ends first returns
// its error, so a request that was cancelled or timed out does not queue behind a hung command.
func (l *repoLocks) acquire(ctx context.Context, key string) (func(), error) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[string]*repoLock)
	}
	entry := l.entries[key]
	if entry == nil {
		entry = &repoLock{turn: make(chan struct{}, 1)}
		l.entries[key] = entry
	}
	entry.users++
	l.mu.Unlock()

	if err := ctx.Err(); err != nil {
		l.leave(key, entry)
		return nil, fmt.Errorf("wait for the repo lock: %w", err)
	}
	select {
	case entry.turn <- struct{}{}:
		return func() {
			<-entry.turn
			l.leave(key, entry)
		}, nil
	case <-ctx.Done():
		l.leave(key, entry)
		return nil, fmt.Errorf("wait for the repo lock: %w", ctx.Err())
	}
}

// leave drops one user of entry and forgets the key when nobody holds or waits for it.
func (l *repoLocks) leave(key string, entry *repoLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry.users--
	if entry.users == 0 && l.entries[key] == entry {
		delete(l.entries, key)
	}
}
