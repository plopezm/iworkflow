package symbols

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// Defaults of the symbol index lifecycle.
const (
	defaultIndexDebounce time.Duration = time.Second
	defaultIndexIdle     time.Duration = 10 * time.Minute
	defaultIndexWorkers  int           = 2
)

// rootInfo says which workspace a root belongs to. The workspace is the git common directory, so a task worktree and
// its repository share one index. main tells the checkout of the repository from its linked worktrees.
type rootInfo struct {
	key  string
	main bool
	// checkout is the main checkout of the repository, so every root of one workspace names the same folder.
	checkout string
}

// pendingRoot is a root whose files changed, and the time from which it may refresh (its debounce). create tells that a
// task event asked for it, which may create the index of the workspace; a change alone never does.
type pendingRoot struct {
	due    time.Time
	main   bool
	create bool
}

// job is one root a refresh lists. force refreshes it even when the index already holds it.
type job struct {
	root   string
	main   bool
	force  bool
	create bool
}

// workspace is the state of one workspace index in memory. Its refresh channel serializes the loads and the refreshes of
// the workspace; the manager lock guards the rest, except what saveMu guards.
type workspace struct {
	key     string
	root    string
	refresh chan struct{}

	// Guarded by manager.mu.
	index    *workspaceIndex
	pending  map[string]pendingRoot
	busy     bool
	cancel   context.CancelFunc
	lastUsed time.Time

	// Guarded by saveMu: a deleted workspace never writes its file again.
	saveMu  sync.Mutex
	deleted bool
}

// manager owns the symbol indexes of the workspaces. Changes are collected per root and refreshed after a debounce, at
// most IndexWorkers refreshes run at once, and an index unused for IndexIdle leaves memory while its file stays. Every
// goroutine it starts is tracked by wg and ends with ctx, which Close cancels.
type manager struct {
	dir      string
	debounce time.Duration
	idle     time.Duration
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	wake     chan struct{}
	workers  chan struct{}
	now      func() time.Time
	maxAge   time.Duration

	mu      sync.Mutex
	roots   map[string]rootInfo
	spaces  map[string]*workspace
	running int
	peak    int
}

// newManager starts the loop of the manager. Close stops it.
func newManager(cfg Config) *manager {
	ctx, cancel := context.WithCancel(context.Background())
	workers := cfg.IndexWorkers
	if workers <= 0 {
		workers = defaultIndexWorkers
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	m := &manager{
		now:      now,
		maxAge:   cfg.IndexMaxAge,
		dir:      cfg.IndexDir,
		debounce: durationOr(cfg.IndexDebounce, defaultIndexDebounce),
		idle:     durationOr(cfg.IndexIdle, defaultIndexIdle),
		ctx:      ctx,
		cancel:   cancel,
		wake:     make(chan struct{}, 1),
		workers:  make(chan struct{}, workers),
		roots:    map[string]rootInfo{},
		spaces:   map[string]*workspace{},
	}
	m.wg.Add(1)
	go m.loop()
	return m
}

// close stops the loop and the refreshes, and waits for them.
func (m *manager) close() {
	m.cancel()
	m.wg.Wait()
}

// loop dispatches the refreshes that are due and sleeps until the next one or until it is woken.
func (m *manager) loop() {
	defer m.wg.Done()
	for {
		wait := m.dispatch()
		var timer *time.Timer
		var fire <-chan time.Time
		if wait >= 0 {
			timer = time.NewTimer(wait)
			fire = timer.C
		}
		select {
		case <-m.ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-m.wake:
		case <-fire:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

// notify wakes the loop. It never blocks: one pending wake-up is enough.
func (m *manager) notify() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// dispatch starts a refresh for each workspace with due roots and no refresh running, releases the indexes that were
// idle for long enough, and returns how long the loop may sleep before the next one (negative: until woken).
func (m *manager) dispatch() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	next := time.Duration(-1)
	earliest := func(wait time.Duration) {
		wait = max(wait, 0)
		if next < 0 || wait < next {
			next = wait
		}
	}
	for _, w := range m.spaces {
		if !w.busy && len(w.pending) > 0 {
			var batch []job
			for root, pending := range w.pending {
				if pending.due.After(now) {
					earliest(pending.due.Sub(now))
					continue
				}
				batch = append(batch, job{root: root, main: pending.main, force: true, create: pending.create})
				delete(w.pending, root)
			}
			if len(batch) > 0 {
				w.busy = true
				ctx, cancel := context.WithCancel(m.ctx)
				w.cancel = cancel
				m.wg.Add(1)
				go m.runJob(ctx, cancel, w, batch)
			}
		}
		if w.index != nil && !w.busy && len(w.pending) == 0 {
			idle := now.Sub(w.lastUsed)
			if idle >= m.idle {
				w.index = nil
			} else {
				earliest(m.idle - idle)
			}
		}
	}
	return next
}

// runJob is the background refresh of one workspace. It waits for a worker and for the workspace, then refreshes the
// batch. A refresh that fails is logged; the next change of the root refreshes it again.
func (m *manager) runJob(ctx context.Context, cancel context.CancelFunc, w *workspace, batch []job) {
	defer m.wg.Done()
	defer func() {
		cancel()
		m.mu.Lock()
		w.busy = false
		w.cancel = nil
		m.mu.Unlock()
		m.notify()
	}()
	if err := m.acquireWorker(ctx); err != nil {
		return
	}
	defer m.releaseWorker()
	if err := lockRefresh(ctx, w); err != nil {
		return
	}
	defer unlockRefresh(w)
	if !m.mayCreate(w, batch) {
		return
	}
	index, _ := m.indexOf(w)
	err := m.process(ctx, w, index, batch)
	m.touch(w)
	if err != nil && ctx.Err() == nil {
		slog.Warn("symbol index refresh failed", "workspace", w.key, "error", err)
	}
}

// acquireWorker waits for one of the refresh workers and counts it as running.
func (m *manager) acquireWorker(ctx context.Context) error {
	select {
	case m.workers <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller reports the cancellation
	}
	m.mu.Lock()
	m.running++
	m.peak = max(m.peak, m.running)
	m.mu.Unlock()
	return nil
}

// releaseWorker gives back a worker taken by acquireWorker.
func (m *manager) releaseWorker() {
	m.mu.Lock()
	m.running--
	m.mu.Unlock()
	<-m.workers
}

// lockRefresh takes the refresh channel of the workspace, which serializes its loads and refreshes.
func lockRefresh(ctx context.Context, w *workspace) error {
	select {
	case w.refresh <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller reports the cancellation
	}
}

func unlockRefresh(w *workspace) {
	<-w.refresh
}

// indexOf returns the index of the workspace, read from its file when it is not in memory. loaded reports that it was read
// now. The caller holds the refresh channel.
func (m *manager) indexOf(w *workspace) (*workspaceIndex, bool) {
	m.mu.Lock()
	index := w.index
	m.mu.Unlock()
	if index != nil {
		return index, false
	}
	loaded := loadIndex(m.dir, w.key)
	m.mu.Lock()
	w.index = loaded
	w.lastUsed = time.Now()
	m.mu.Unlock()
	return loaded, true
}

// process refreshes the roots of batch, and the worktrees whose base changed when the main checkout is in it, then saves
// the index. A root the index holds already is skipped unless its job forces it. The caller holds the refresh channel and a
// worker.
func (m *manager) process(ctx context.Context, w *workspace, index *workspaceIndex, batch []job) error {
	todo := map[string]job{}
	for _, item := range batch {
		current := todo[item.root]
		current.root = item.root
		current.main = current.main || item.main
		current.force = current.force || item.force
		todo[item.root] = current
	}
	for _, item := range batch {
		if !item.main {
			continue
		}
		for _, root := range index.overlayRoots() {
			if _, listed := todo[root]; !listed {
				todo[root] = job{root: root, force: true}
			}
		}
	}
	jobs := make([]job, 0, len(todo))
	for _, item := range todo {
		jobs = append(jobs, item)
	}
	slices.SortFunc(jobs, func(a job, b job) int {
		if a.main != b.main {
			if a.main {
				return -1
			}
			return 1
		}
		return strings.Compare(a.root, b.root)
	})
	var firstErr error
	for _, item := range jobs {
		if err := ctx.Err(); err != nil {
			return err //nolint:wrapcheck // the caller reports the cancellation
		}
		if !item.force && index.has(item.root) {
			continue
		}
		if removedRoot(item.root) {
			index.dropRoot(item.root)
			continue
		}
		if err := m.refreshRoot(ctx, index, item); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := m.save(w, index); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// refreshRoot lists one root and publishes its listing to the index.
func (m *manager) refreshRoot(ctx context.Context, index *workspaceIndex, item job) error {
	real, err := filepath.EvalSymlinks(item.root)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the caller's log line
	}
	listing, stats, fresh, err := listRoot(ctx, item.root, real, index.statsOf(item.root), index.blobs)
	if err != nil {
		return err
	}
	index.commit(item.root, item.main, listing, stats, fresh, m.now())
	return nil
}

// save writes the index of the workspace unless the workspace was deleted.
func (m *manager) save(w *workspace, index *workspaceIndex) error {
	w.saveMu.Lock()
	defer w.saveMu.Unlock()
	if w.deleted {
		return nil
	}
	return saveIndex(m.dir, index)
}

// workspaceOf returns the state of the workspace key, created on first use.
func (m *manager) workspaceOf(key string, root string) *workspace {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.spaces[key]
	if !ok {
		w = &workspace{key: key, root: root, refresh: make(chan struct{}, 1), pending: map[string]pendingRoot{}}
		m.spaces[key] = w
	}
	return w
}

// infoOf resolves the workspace and the role of root, and remembers them. A root that is not a git repository has none.
func (m *manager) infoOf(ctx context.Context, root string) (rootInfo, bool) {
	m.mu.Lock()
	info, known := m.roots[root]
	m.mu.Unlock()
	if known {
		return info, true
	}
	info, ok := rootInfoOf(ctx, root)
	if !ok {
		return rootInfo{}, false
	}
	m.mu.Lock()
	m.roots[root] = info
	m.mu.Unlock()
	return info, true
}

// rootInfoOf asks git for the common directory of root and whether root is the checkout that owns it.
func rootInfoOf(ctx context.Context, root string) (rootInfo, bool) {
	//nolint:gosec // argv only: root is an absolute project path and no value goes through a shell.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "-c", "core.fsmonitor=false", "rev-parse", "--git-common-dir", "--absolute-git-dir")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return rootInfo{}, false
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 {
		return rootInfo{}, false
	}
	common := strings.TrimSpace(lines[0])
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return rootInfo{}, false
	}
	gitDir, err := filepath.EvalSymlinks(strings.TrimSpace(lines[1]))
	if err != nil {
		return rootInfo{}, false
	}
	sum := sha256.Sum256([]byte(common))
	checkout := root
	if filepath.Base(common) == ".git" {
		checkout = filepath.Dir(common)
	}
	return rootInfo{key: hex.EncodeToString(sum[:16]), main: gitDir == common, checkout: checkout}, true
}

// changed schedules a refresh of root after the debounce. A change of the checkout also refreshes its worktrees.
func (m *manager) changed(root string) {
	info, ok := m.infoOf(m.ctx, root)
	if !ok {
		return
	}
	m.schedule(m.workspaceOf(info.key, info.checkout), root, info.main, false)
}

// prewarm schedules the index of root to be built in background, for a task event that starts on its workspace.
func (m *manager) prewarm(root string) {
	info, ok := m.infoOf(m.ctx, root)
	if !ok {
		return
	}
	m.schedule(m.workspaceOf(info.key, info.checkout), root, info.main, true)
}

// mayCreate reports whether a refresh may create the index of its workspace: a prewarm may, and so may a refresh of an index
// that is in memory or in its file. A change alone never creates an index.
func (m *manager) mayCreate(w *workspace, batch []job) bool {
	for _, item := range batch {
		if item.create {
			return true
		}
	}
	m.mu.Lock()
	loaded := w.index != nil
	m.mu.Unlock()
	if loaded {
		return true
	}
	if m.dir == "" {
		return false
	}
	_, err := os.Stat(indexFilePath(m.dir, w.key))
	return err == nil
}

// loaded lists one root of each workspace whose index is in memory, in order.
func (m *manager) loaded() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var roots []string
	for _, w := range m.spaces {
		if w.index != nil {
			roots = append(roots, w.root)
		}
	}
	slices.Sort(roots)
	return roots
}

// schedule sets the debounce of root: its refresh waits for the debounce after the last change.
func (m *manager) schedule(w *workspace, root string, main bool, create bool) {
	m.mu.Lock()
	pending := w.pending[root]
	pending.main = pending.main || main
	pending.create = pending.create || create
	pending.due = time.Now().Add(m.debounce)
	w.pending[root] = pending
	m.mu.Unlock()
	m.notify()
}

// search answers root from the index it holds, ranked for query.
func (m *manager) search(ctx context.Context, root string, query models.SymbolQuery) ([]models.Symbol, error) {
	found, err := m.all(ctx, root)
	if err != nil {
		return nil, err
	}
	return rankSymbols(found, query), nil
}

// all returns every declaration of root the index holds, in no particular order. When the index is not in memory, or root is
// not in it yet, it loads or builds it first, and waits for that; otherwise it answers at once and any pending refresh runs in
// background.
func (m *manager) all(ctx context.Context, root string) ([]models.Symbol, error) {
	info, ok := m.infoOf(ctx, root)
	if !ok {
		return nil, nil
	}
	w := m.workspaceOf(info.key, info.checkout)
	if found, ok := m.answer(w, root); ok {
		return found, nil
	}
	if err := m.acquireWorker(ctx); err != nil {
		return nil, err
	}
	defer m.releaseWorker()
	if err := lockRefresh(ctx, w); err != nil {
		return nil, err
	}
	defer unlockRefresh(w)
	index, loaded := m.indexOf(w)
	if loaded && index.has(root) {
		m.schedule(w, root, info.main, false)
	} else if err := m.process(ctx, w, index, []job{{root: root, main: info.main}}); err != nil {
		return nil, err
	}
	m.touch(w)
	found, _ := index.symbolsOf(root)
	return found, nil
}

// answer returns the declarations of root from the index in memory, if it holds root.
func (m *manager) answer(w *workspace, root string) ([]models.Symbol, bool) {
	m.mu.Lock()
	index := w.index
	if index != nil {
		w.lastUsed = time.Now()
	}
	m.mu.Unlock()
	if index == nil {
		return nil, false
	}
	m.notify() // the loop arms the idle release of the workspace from this use
	found, ok := index.symbolsOf(root)
	// The answer is what the index holds; a root that is due refreshes in background, once until its refresh is queued.
	if due, main := index.refreshDue(root, m.now(), m.maxAge); ok && due {
		m.mu.Lock()
		if _, queued := w.pending[root]; !queued {
			w.pending[root] = pendingRoot{due: time.Now().Add(m.debounce), main: main}
		}
		m.mu.Unlock()
		m.notify()
	}
	return found, ok
}

// touch records a use of the workspace, which postpones its idle release.
func (m *manager) touch(w *workspace) {
	m.mu.Lock()
	w.lastUsed = time.Now()
	m.mu.Unlock()
	m.notify()
}

// release drops the index of the workspace of root from memory and cancels its refresh. Its file stays.
func (m *manager) release(root string) {
	info, ok := m.infoOf(m.ctx, root)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	w, known := m.spaces[info.key]
	if !known {
		return
	}
	w.pending = map[string]pendingRoot{}
	if w.cancel != nil {
		w.cancel()
	}
	w.index = nil
}

// forget drops the index of the workspace of root from memory and deletes its file. A refresh that runs now does not write
// the file again.
func (m *manager) forget(root string) {
	info, ok := m.infoOf(m.ctx, root)
	if !ok {
		return
	}
	m.mu.Lock()
	w, known := m.spaces[info.key]
	delete(m.spaces, info.key)
	if known {
		w.pending = map[string]pendingRoot{}
		if w.cancel != nil {
			w.cancel()
		}
		w.index = nil
	}
	m.mu.Unlock()
	if !known {
		if err := removeIndexFile(m.dir, info.key); err != nil {
			slog.Warn("could not delete the symbol index", "workspace", info.key, "error", err)
		}
		return
	}
	w.saveMu.Lock()
	defer w.saveMu.Unlock()
	w.deleted = true
	if err := removeIndexFile(m.dir, info.key); err != nil {
		slog.Warn("could not delete the symbol index", "workspace", info.key, "error", err)
	}
}

// status reports the index of root.
func (m *manager) status(root string) IndexStatus {
	info, ok := m.infoOf(m.ctx, root)
	if !ok {
		return IndexStatus{}
	}
	m.mu.Lock()
	var index *workspaceIndex
	var running bool
	if w, known := m.spaces[info.key]; known {
		index = w.index
		running = w.busy
	}
	m.mu.Unlock()
	status := IndexStatus{Loaded: index != nil, Running: running}
	if index != nil {
		status.Refreshes, status.Files = index.statusOf(root)
	}
	return status
}

// stats reports the indexing as a whole.
func (m *manager) stats() Stats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Stats{PeakRunning: m.peak}
}
