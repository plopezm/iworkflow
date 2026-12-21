package tools

import "sync"

// pathLocks serializes work per path, so two edits of one file cannot read the same text and lose one change. An
// entry exists only while someone holds or waits for it, so the map does not grow with the files touched.
type pathLocks struct {
	mu    sync.Mutex
	locks map[string]*pathLock
}

type pathLock struct {
	mu   sync.Mutex
	refs int
}

// lock takes the lock of path and returns the function that releases it.
func (p *pathLocks) lock(path string) func() {
	p.mu.Lock()
	if p.locks == nil {
		p.locks = make(map[string]*pathLock)
	}
	entry := p.locks[path]
	if entry == nil {
		entry = &pathLock{}
		p.locks[path] = entry
	}
	entry.refs++
	p.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		p.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(p.locks, path)
		}
		p.mu.Unlock()
	}
}
