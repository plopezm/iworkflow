package bots_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// unusedDataFolder is a data folder no test directory is in or holds, for the fixtures that do not concern it.
const unusedDataFolder string = "/nonexistent-iwf-data"

// toolBotID is the id of the bot the tool fixtures run as. It is also the actor the guard audits.
const toolBotID string = "bot1"

// toolClock is the fixed clock of the guard in tool tests.
type toolClock struct{}

// Now returns a fixed instant.
func (toolClock) Now() time.Time { return time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC) }

// toolIDs numbers identifiers for pending requests and runs.
type toolIDs struct{ n atomic.Int64 }

// NewID returns the next identifier.
func (ids *toolIDs) NewID() string { return fmt.Sprintf("id-%d", ids.n.Add(1)) }

// botRepo serves one bot. The tools only read the bot's directory through it.
type botRepo struct {
	outbound.BotRepository
	bot models.Bot
}

// GetBot returns the bot when the id matches.
func (r botRepo) GetBot(_ context.Context, id string) (models.Bot, error) {
	if id != r.bot.ID() {
		return models.Bot{}, fmt.Errorf("bot %s not found", id)
	}
	return r.bot, nil
}

// passThroughSandbox stands in for an operating-system sandbox. It passes its self-test and runs commands unchanged,
// so the executor takes the sandboxed path (no per-command grant) without bubblewrap. It isolates nothing.
type passThroughSandbox struct{}

// Name identifies the stand-in in audit events.
func (passThroughSandbox) Name() string { return "test-passthrough" }

// Wrap returns argv unchanged.
func (passThroughSandbox) Wrap(_ guard.Confinement, argv []string) ([]string, error) {
	return append([]string(nil), argv...), nil
}

// toolFixture is one bot with its directory, an outside directory, a guard, an executor and the registry the run loop
// uses to reach the tools.
type toolFixture struct {
	t        *testing.T
	root     string
	outside  string
	bot      models.Bot
	g        *guard.Guard
	store    *guard.MemoryStore
	audit    *guard.MemoryAuditor
	exec     *guard.Executor
	registry *application.ToolRegistry
}

// resolvedDir returns a fresh directory whose path is already resolved.
func resolvedDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// newToolBot builds a bot whose directory is root and whose toolsets are given. The bot is saved as the repository saves it: it
// carries the real path root had then.
func newToolBot(t *testing.T, root string, toolsets ...models.Toolset) models.Bot {
	t.Helper()
	bot, err := models.NewBot(toolBotID, models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: root, Toolsets: toolsets,
	})
	require.NoError(t, err)
	real, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	bot, err = bot.WithRealWorkdir(real)
	require.NoError(t, err)
	return bot
}

// newToolFixture builds the fixture for a bot with the fs and bash toolsets. sandboxes configure the executor; none
// means every command needs a grant.
func newToolFixture(t *testing.T, sandboxes ...guard.Sandbox) toolFixture {
	t.Helper()
	root := resolvedDir(t)
	bot := newToolBot(t, root, models.ToolFS, models.ToolBash)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	roots := tools.NewBotRoots(botRepo{bot: bot}, unusedDataFolder)
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: audit, Clock: toolClock{}})
	require.NoError(t, err)
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard: g, Auditor: audit, Clock: toolClock{}, IDs: &toolIDs{}, Sandboxes: sandboxes,
	})
	require.NoError(t, err)
	provider, err := tools.NewBotTools(g, ex, roots)
	require.NoError(t, err)
	return toolFixture{
		t: t, root: root, outside: resolvedDir(t), bot: bot, g: g, store: store, audit: audit, exec: ex,
		registry: application.NewToolRegistry(provider),
	}
}

// tool returns the offered tool with the given name, failing the test when the bot is not offered it.
func (f toolFixture) tool(name string) outbound.Tool {
	f.t.Helper()
	for _, tool := range f.registry.For(context.Background(), f.bot) {
		if tool.Name() == name {
			return tool
		}
	}
	f.t.Fatalf("tool %q is not offered to the bot", name)
	return nil
}

// call runs the named tool with args encoded as JSON and returns its output and error, as the run loop sees them.
func (f toolFixture) call(name string, args map[string]any) (string, error) {
	f.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(f.t, err)
	return f.tool(name).Execute(context.Background(), raw)
}

// pendingFor returns the id of the open request for action on target, failing the test when there is none.
func (f toolFixture) pendingFor(action guard.Action, target string) guard.PendingID {
	f.t.Helper()
	pending, found, err := f.store.Pending(context.Background(), toolBotID, action, target)
	require.NoError(f.t, err)
	require.True(f.t, found, "no pending request for %s %s", action, target)
	return pending.ID
}

// allow answers the open request for action on target with decision.
func (f toolFixture) allow(action guard.Action, target string, decision guard.Decision) {
	f.t.Helper()
	require.NoError(f.t, f.g.Resolve(context.Background(), f.pendingFor(action, target), decision, "pablo"))
}

// requestCount returns how many permission requests the audit log holds.
func (f toolFixture) requestCount() int {
	count := 0
	for _, event := range f.audit.Events() {
		if event.Outcome == guard.OutcomeRequested {
			count++
		}
	}
	return count
}

// runCount returns how many commands started, according to the audit log.
func (f toolFixture) runCount() int {
	count := 0
	for _, event := range f.audit.Events() {
		if event.Outcome == guard.OutcomeRunStarted {
			count++
		}
	}
	return count
}

// writeTestFile creates or replaces path with content, creating its parents.
func writeTestFile(t *testing.T, path string, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// entryNames lists the names in dir, sorted by os.ReadDir.
func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
