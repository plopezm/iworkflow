package symbols

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// Contract verified against the codegraph CLI (see the CodeGraph help):
//   codegraph --no-color sync -q <root>                      freshen the index; exit 0 on success
//   codegraph --no-color query -p <root> -j -l <n> -- <text> JSON array of {"node": {"kind", "name",
//                                                            "filePath", "startLine"}, "score"} on stdout
// "--" stops the query being read as a flag. The "Results truncated" note goes to stderr, so stdout stays
// JSON. Without an index the CLI prints a message and exits 1.

const (
	codegraphIndexDir string = ".codegraph"
	codegraphName     string = "codegraph"
	// maxCodegraphOutput bounds what a query may print; more is treated as a failure.
	maxCodegraphOutput int = 1 << 20
	// codegraphWaitDelay stops a child that keeps the pipes open from hanging the search.
	codegraphWaitDelay  time.Duration = 2 * time.Second
	defaultSyncTimeout  time.Duration = 15 * time.Second
	defaultQueryTimeout time.Duration = 5 * time.Second
	// codegraphSyncInterval is how long a sync of a root is reused. A search within it asks the index as the last sync left
	// it, so a search does not start `codegraph sync` every time, and a failed sync is not retried on every search either.
	codegraphSyncInterval time.Duration = 30 * time.Second
)

var errOutputTooLarge = errors.New("codegraph output exceeds the limit")

// codegraphClient runs the codegraph CLI with argv only (no shell).
type codegraphClient struct {
	binary       string
	syncTimeout  time.Duration
	queryTimeout time.Duration
	now          func() time.Time

	mu    sync.Mutex
	roots map[string]*rootSync
}

// rootSync is the sync state of one root: slot holds one token while a sync of the root runs, so syncs of a root never
// overlap, and the outcome of the last attempt is reused for codegraphSyncInterval.
type rootSync struct {
	slot   chan struct{}
	tried  bool
	at     time.Time
	synced bool
}

func newCodegraphClient(cfg Config) *codegraphClient {
	binary := cfg.CodegraphBinary
	if binary == "" {
		binary = codegraphName
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &codegraphClient{
		binary:       binary,
		syncTimeout:  durationOr(cfg.CodegraphSyncTimeout, defaultSyncTimeout),
		queryTimeout: durationOr(cfg.CodegraphQueryTimeout, defaultQueryTimeout),
		now:          now,
		roots:        map[string]*rootSync{},
	}
}

// rootState returns the sync state of root, created on first use.
func (c *codegraphClient) rootState(root string) *rootSync {
	c.mu.Lock()
	defer c.mu.Unlock()
	state, ok := c.roots[root]
	if !ok {
		state = &rootSync{slot: make(chan struct{}, 1)}
		c.roots[root] = state
	}
	return state
}

// ensureSynced freshens the index of root unless the last attempt is recent enough. Concurrent callers of one root wait for
// the running sync and then reuse its outcome. It reports whether the index is usable; a cancelled wait or sync records
// nothing, so the next search asks again.
func (c *codegraphClient) ensureSynced(ctx context.Context, binary string, root string) bool {
	state := c.rootState(root)
	select {
	case state.slot <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	defer func() { <-state.slot }()
	now := c.now()
	if state.tried && now.Sub(state.at) < codegraphSyncInterval {
		return state.synced
	}
	_, err := c.run(ctx, binary, c.syncTimeout, "sync", "-q", root)
	if ctx.Err() != nil {
		return false
	}
	state.tried, state.at, state.synced = true, now, err == nil
	return state.synced
}

// search answers from codegraph. ok is false when codegraph is not usable for root, so the caller falls
// back to the light index. An empty result from a working codegraph is ok.
func (c *codegraphClient) search(ctx context.Context, root string, query models.SymbolQuery) ([]models.Symbol, bool) {
	if !hasCodegraphIndex(root) {
		return nil, false
	}
	binary, err := exec.LookPath(c.binary)
	if err != nil {
		return nil, false
	}
	if !c.ensureSynced(ctx, binary, root) {
		return nil, false
	}
	stdout, err := c.run(ctx, binary, c.queryTimeout,
		"query", "-p", root, "-j", "-l", strconv.Itoa(query.Limit()), "--", query.Text())
	if err != nil {
		return nil, false
	}
	found, err := parseCodegraphNodes(stdout, query.Limit())
	if err != nil {
		return nil, false
	}
	return found, true
}

// run executes binary with args after the global --no-color flag, under timeout, and returns stdout.
func (c *codegraphClient) run(ctx context.Context, binary string, timeout time.Duration, args ...string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fullArgs := append([]string{"--no-color"}, args...)
	//nolint:gosec // argv only: the binary is resolved with exec.LookPath and no value goes through a shell.
	cmd := exec.CommandContext(runCtx, binary, fullArgs...)
	stdout := &limitedWriter{limit: maxCodegraphOutput}
	cmd.Stdout = stdout
	cmd.WaitDelay = codegraphWaitDelay
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("codegraph %s: %w", args[0], err)
	}
	return stdout.buf.Bytes(), nil
}

// limitedWriter keeps at most limit bytes and fails the write beyond that, which stops the child.
type limitedWriter struct {
	buf   bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		return 0, errOutputTooLarge
	}
	return w.buf.Write(p) //nolint:wrapcheck // bytes.Buffer never fails
}

// codegraphNode is the part of one `codegraph query -j` entry this adapter reads.
type codegraphNode struct {
	Node struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		FilePath  string `json:"filePath"`
		StartLine int    `json:"startLine"`
	} `json:"node"`
}

// parseCodegraphNodes turns the query JSON into symbols, skipping entries that break the symbol
// invariants (for example a path outside the root) and keeping at most limit (pure).
func parseCodegraphNodes(data []byte, limit int) ([]models.Symbol, error) {
	var nodes []codegraphNode
	if err := json.Unmarshal(data, &nodes); err != nil {
		return nil, fmt.Errorf("parse codegraph output: %w", err)
	}
	found := make([]models.Symbol, 0, min(len(nodes), limit))
	for _, entry := range nodes {
		if len(found) == limit {
			break
		}
		symbol, err := models.NewSymbol(entry.Node.Name, models.SymbolKind(entry.Node.Kind),
			filepath.ToSlash(entry.Node.FilePath), entry.Node.StartLine)
		if err != nil {
			continue
		}
		found = append(found, symbol)
	}
	return found, nil
}

// hasCodegraphIndex reports whether root holds a `.codegraph` directory.
func hasCodegraphIndex(root string) bool {
	info, err := os.Stat(filepath.Join(root, codegraphIndexDir))
	return err == nil && info.IsDir()
}

func durationOr(value time.Duration, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}
