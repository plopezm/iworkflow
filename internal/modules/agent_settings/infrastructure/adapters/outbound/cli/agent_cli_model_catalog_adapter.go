package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	corecatalog "iworkflow/internal/core/modelcatalog"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

const (
	listModelsTimeout = 10 * time.Second
	listModelsFlag    = "--list-models"
	// exitCommandNotFound is the exit code POSIX shells (and fish) return for an unknown command.
	exitCommandNotFound = 127
	// modelsCacheTTL: listing models starts an agent process (and with it its MCP servers), so the
	// result is reused for this long instead of spawning one process per query. The catalog is read on
	// every edit page, so a short TTL makes the page pay for a process start (slow on a network
	// filesystem) after any pause.
	modelsCacheTTL = 5 * time.Minute
	// claudeProvider: Claude Code has no `--list-models`; its models are chosen by alias (`claude --model`), listed by the
	// shared core catalog.
	claudeProvider = "anthropic"
)

// timeoutMessage is the text of the catalog error when a listing runs out of time.
const timeoutMessage = "tiempo de espera agotado listando modelos"

// cacheEntry is a model listing and when it was fetched.
type cacheEntry struct {
	fetchedAt time.Time
	models    []models.ModelRef
}

// AgentCLIModelCatalogAdapter lists the models of each runtime by running `<bin> --list-models`
// (Cursor uses ACP and Claude a static list). A runtime without a registered binary has no models.
type AgentCLIModelCatalogAdapter struct {
	bins    map[models.AgentRuntime]string
	timeout time.Duration
	clock   func() time.Time

	mu        sync.Mutex
	cache     map[models.AgentRuntime]cacheEntry
	installed map[models.AgentRuntime]installedEntry
	// flights holds the probes in flight by key: concurrent cold-cache probes of one runtime share a single login shell.
	flights map[string]*probeFlight
	// closed refuses new probes once Close has run.
	closed bool
	// probesDone holds one count per probe goroutine; Close waits for them.
	probesDone sync.WaitGroup
	// generation counts the rescans; a probe only writes its answer while its generation is still the current one.
	generation uint64
	// probe asks whether bin resolves; replaced in tests.
	probe func(ctx context.Context, bin string) probeResult
}

var (
	_ outbound.ModelCatalogPort = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.ModelFetchPort   = (*AgentCLIModelCatalogAdapter)(nil)
)

// NewAgentCLIModelCatalogAdapter builds the adapter with the binary of each runtime.
func NewAgentCLIModelCatalogAdapter(bins map[models.AgentRuntime]string) *AgentCLIModelCatalogAdapter {
	copied := make(map[models.AgentRuntime]string, len(bins))
	for runtime, bin := range bins {
		copied[runtime] = bin
	}
	return &AgentCLIModelCatalogAdapter{
		bins:    copied,
		timeout: listModelsTimeout,
		clock:   time.Now,
		cache:   make(map[models.AgentRuntime]cacheEntry),

		installed: make(map[models.AgentRuntime]installedEntry),
		flights:   make(map[string]*probeFlight),
		probe: func(ctx context.Context, bin string) probeResult {
			return probeInstalled(ctx, bin, os.Environ())
		},
	}
}

// List returns the models available for runtime.
func (a *AgentCLIModelCatalogAdapter) List(ctx context.Context, runtime models.AgentRuntime) ([]models.ModelRef, error) {
	if runtime == models.RuntimeClaude {
		return claudeModels(), nil
	}
	if _, registered := a.bins[runtime]; !registered {
		return make([]models.ModelRef, 0), nil
	}
	return a.cached(runtime, func() ([]models.ModelRef, error) {
		return a.list(ctx, runtime)
	})
}

// Fetch lists the models of runtime right now, bypassing the cache, and reports the executable that answered.
func (a *AgentCLIModelCatalogAdapter) Fetch(ctx context.Context, runtime models.AgentRuntime) (models.ModelListing, error) {
	// A runtime without an executable cannot be listed. An empty success would overwrite its last good list.
	if _, registered := a.bins[runtime]; !registered {
		return models.ModelListing{}, agenterrors.Catalog(fmt.Sprintf("el agente %s no tiene ejecutable registrado", runtime)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	list, err := a.list(ctx, runtime)
	if err != nil {
		return models.ModelListing{}, err
	}
	return models.ModelListing{Models: list, Bin: a.bins[runtime]}, nil
}

// list runs the listing of runtime without touching the cache.
func (a *AgentCLIModelCatalogAdapter) list(ctx context.Context, runtime models.AgentRuntime) ([]models.ModelRef, error) {
	if runtime == models.RuntimeClaude {
		return claudeModels(), nil
	}
	bin, registered := a.bins[runtime]
	if !registered {
		return make([]models.ModelRef, 0), nil
	}
	switch runtime {
	case models.RuntimeCursor:
		return listCursorModels(ctx, bin, os.Environ(), cursorCatalogTimeout)
	case models.RuntimeAgy:
		return listAgyModels(ctx, bin, os.Environ(), agyCatalogTimeout)
	case models.RuntimeCodex:
		return listCodexModels(ctx, bin, os.Environ(), codexCatalogTimeout)
	default:
		return a.runListModels(ctx, bin)
	}
}

// cached returns the models of runtime while they are fresh; otherwise it runs fetch and keeps the
// result. The lock is held only to read and to write: holding it while the CLI runs would make
// every other listing wait for the whole timeout. Failures are not cached.
func (a *AgentCLIModelCatalogAdapter) cached(runtime models.AgentRuntime, fetch func() ([]models.ModelRef, error)) ([]models.ModelRef, error) {
	a.mu.Lock()
	entry, found := a.cache[runtime]
	a.mu.Unlock()
	if found && a.clock().Sub(entry.fetchedAt) < modelsCacheTTL {
		return cloneModels(entry.models), nil
	}
	fetched, err := fetch()
	if err != nil {
		return nil, err //nolint:wrapcheck // catalog errors are domain errors; passed unchanged
	}
	a.mu.Lock()
	a.cache[runtime] = cacheEntry{fetchedAt: a.clock(), models: cloneModels(fetched)}
	a.mu.Unlock()
	return fetched, nil
}

// runListModels runs `<bin> --list-models` through the login shell and parses its table.
func (a *AgentCLIModelCatalogAdapter) runListModels(ctx context.Context, bin string) ([]models.ModelRef, error) {
	boundedCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	command := listModelsCommand(boundedCtx, bin, os.Environ())
	output, err := command.Output()
	if err != nil {
		if errors.Is(boundedCtx.Err(), context.DeadlineExceeded) {
			return nil, agenterrors.Catalog(timeoutMessage) //nolint:wrapcheck // domain constructor returns a domain error
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == exitCommandNotFound {
				// The executable is not installed: that is not an error, the runtime simply has no models.
				return make([]models.ModelRef, 0), nil
			}
			return nil, agenterrors.Catalog(fmt.Sprintf("%s --list-models falló: %s", bin, exitErr.Stderr)) //nolint:wrapcheck // domain constructor returns a domain error
		}
		return nil, agenterrors.Catalog(fmt.Sprintf("no se pudo ejecutar %s: %v", bin, err)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return parseModelTable(string(output)), nil
}

// listModelsCommand is `<bin> --list-models` run by the login shell with a clean environment that
// only keeps the session variables of vars. The process is killed when ctx ends.
func listModelsCommand(ctx context.Context, bin string, vars []string) *exec.Cmd {
	invocation := loginShellInvocation(bin, []string{listModelsFlag}, vars)
	command := exec.CommandContext(ctx, invocation.Shell, invocation.Args...)
	command.Env = invocation.Env
	// A pipe inherited by a grandchild must not keep Output waiting after the kill.
	command.WaitDelay = time.Second
	return command
}

// parseModelTable reads the `--list-models` table: a header `provider model context max-out
// thinking images` followed by one row per model. Rows without two columns are skipped.
func parseModelTable(text string) []models.ModelRef {
	result := make([]models.ModelRef, 0)
	lines := splitLines(text)
	if len(lines) > 0 {
		lines = lines[1:] // header
	}
	for _, line := range lines {
		columns := strings.Fields(line)
		if len(columns) < 2 {
			continue
		}
		result = append(result, models.ModelRef{Provider: columns[0], Model: columns[1]})
	}
	return result
}

// splitLines splits like Rust's str::lines: a trailing newline does not add an empty line, and a
// carriage return before the newline is dropped.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

func claudeModels() []models.ModelRef {
	aliases := corecatalog.ClaudeAliases()
	result := make([]models.ModelRef, 0, len(aliases))
	for _, alias := range aliases {
		result = append(result, models.ModelRef{Provider: claudeProvider, Model: alias})
	}
	return result
}

func cloneModels(source []models.ModelRef) []models.ModelRef {
	result := make([]models.ModelRef, len(source))
	copy(result, source)
	return result
}
