package irelay

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"time"

	"iworkflow/internal/core/relayproto"
)

const (
	readHeaderTimeout time.Duration = 10 * time.Second
	idleTimeout       time.Duration = 2 * time.Minute
	shutdownTimeout   time.Duration = 5 * time.Second
)

// ErrNoEventHub reports a constructor that was given no event hub. The node's producers publish into the hub and the
// event stream reads from it, so a node without one cannot serve its events.
var ErrNoEventHub error = errors.New("the relay node needs an event hub")

// LoadIdentity returns the node certificate saved in dataDir, creating it on first use. The fingerprint stays the
// same across restarts, so the master keeps accepting the node.
func LoadIdentity(dataDir string, name string, now time.Time) (relayproto.Identity, error) {
	identity, err := relayproto.LoadOrCreateIdentity(dataDir, name, now)
	if err != nil {
		return relayproto.Identity{}, fmt.Errorf("load the node identity: %w", err)
	}
	return identity, nil
}

// Option configures a node that NewHandler or ServeListener builds.
type Option func(*nodeOptions)

type nodeOptions struct {
	agentBins map[string]string
	symbols   SymbolIndex
	navigator Navigator
}

// SymbolIndex finds the declarations of a task worktree by approximate name. The composition root of the node binds the
// project_tree symbol searcher to it, so this package never imports a module. A node built without an index does not serve
// the symbol route.
type SymbolIndex interface {
	// Search returns at most limit declarations under root whose names approximately match text, best match first.
	Search(ctx context.Context, root string, text string, limit int) ([]relayproto.WorktreeSymbol, error)
}

// WithSymbolIndex gives the node the index that answers the symbol route.
func WithSymbolIndex(index SymbolIndex) Option {
	return func(o *nodeOptions) { o.symbols = index }
}

// WithNavigator gives the node the navigation that answers the definition and import routes.
func WithNavigator(navigator Navigator) Option {
	return func(o *nodeOptions) { o.navigator = navigator }
}

// WithAgentBins gives the agent programs the operator's paths (irelay --agent-bin name=path): a launch of name runs the file
// at its path, and the capability route reports it. An invalid entry fails the node before it serves.
func WithAgentBins(bins map[string]string) Option {
	return func(o *nodeOptions) { o.agentBins = bins }
}

// NewHandler is the node's HTTP surface: the handshake, the capability route, the code transfer routes under
// relayproto.GitBasePath, the terminal stream and the event stream, all of which work inside roots. The event stream reads
// from hub, the one the node's producers publish into. It returns ErrNoEventHub when hub is nil: there is no default hub,
// because a private one would never see the events the node publishes.
func NewHandler(identity relayproto.Identity, roots Roots, limits Limits, hub *EventHub, logger *slog.Logger, opts ...Option) (http.Handler, error) {
	if hub == nil {
		return nil, ErrNoEventHub
	}
	var cfg nodeOptions
	for _, opt := range opts {
		opt(&cfg)
	}
	programs, err := NewPrograms(cfg.agentBins)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, relayproto.HelloHandler(identity))
	NewAgentProgramsHandler(programs).Mount(mux)
	git := NewGitHandler(roots, limits, logger)
	git.symbols = cfg.symbols
	git.navigator = cfg.navigator
	git.Mount(mux)
	terminal := NewTerminalHandler(roots, logger)
	terminal.programs = programs
	terminal.Mount(mux)
	mux.Handle("POST "+relayproto.EventsPath, relayproto.RequireVersion(http.HandlerFunc(hub.serve)))
	return mux, nil
}

// Serve validates cfg, loads or creates the node identity, listens on cfg.Listen and serves until ctx is cancelled.
// A cancelled context is a clean stop and returns nil. A nil hub is refused before anything is created or bound.
func Serve(ctx context.Context, cfg Config, hub *EventHub, logger *slog.Logger) error {
	if hub == nil {
		return ErrNoEventHub
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid irelay configuration: %w", err)
	}
	roots, err := NewRoots(cfg.Roots)
	if err != nil {
		return fmt.Errorf("invalid roots: %w", err)
	}
	identity, err := LoadIdentity(cfg.DataDir, cfg.Name, time.Now())
	if err != nil {
		return err
	}
	ln, err := Listen(ctx, cfg.Listen)
	if err != nil {
		return err
	}
	return ServeListener(ctx, ln, identity, cfg.MasterFingerprint, roots, cfg.Limits, hub, logger)
}

// Listen binds the address the node serves on. Binding is not a wait: a context cancelled before the call still binds,
// so a cancelled node stops cleanly through ServeListener. The caller can read the bound address before serving.
func Listen(ctx context.Context, addr string) (net.Listener, error) {
	var listenConfig net.ListenConfig
	ln, err := listenConfig.Listen(context.WithoutCancel(ctx), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}
	return ln, nil
}

// ServeListener serves the node on an existing listener, accepting only the master whose fingerprint is given. Git
// requests may only touch the given roots, and the event stream reads from hub. It owns the serve goroutine and always
// waits for it before returning, so nothing outlives the call. A nil hub returns ErrNoEventHub before serving; the
// listener is left open for the caller.
func ServeListener(ctx context.Context, ln net.Listener, identity relayproto.Identity, masterFingerprint string, roots Roots, limits Limits, hub *EventHub, logger *slog.Logger, opts ...Option) error {
	if hub == nil {
		return ErrNoEventHub
	}
	if logger == nil {
		logger = slog.Default()
	}
	handler, err := NewHandler(identity, roots, limits, hub, logger, opts...)
	if err != nil {
		return err
	}
	tlsConfig := relayproto.ServerTLS(identity, masterFingerprint)
	// There is no ReadTimeout on purpose: it would cap the whole upload and cut a long bundle that is still moving. The
	// body is bounded per read instead (see idleReader), and the idle timeout closes quiet keep-alive connections.
	srv := &http.Server{
		Handler:           handler,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
	logger.Info("irelay listening", "addr", ln.Addr().String(), "node", identity.Name, "fingerprint", identity.Fingerprint)

	// The agent events producer publishes the hook lines of the node's events files into the hub. It is owned here: it stops
	// with the server, and this call returns only after it did.
	eventsDir, err := roots.Resolve(path.Join(cacheDirName, agentEventsDirName))
	if err != nil {
		return fmt.Errorf("resolve the agent events folder: %w", err)
	}
	producerCtx, stopProducer := context.WithCancel(ctx)
	producerDone := make(chan error, 1)
	go func() {
		producerDone <- NewAgentEventProducer(eventsDir, hub, logger).Run(producerCtx, agentEventsScanEvery)
	}()
	defer func() {
		stopProducer()
		<-producerDone //nolint:errcheck // the producer only returns an error for an invalid interval, which is a constant
	}()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(tls.NewListener(ln, tlsConfig))
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve relay channels: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		closeErr := srv.Close()
		<-serveErr //nolint:errcheck // Serve returns http.ErrServerClosed here; the stop error above is the one to report
		return fmt.Errorf("stop relay server: %w", errors.Join(err, closeErr))
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve relay channels: %w", err)
	}
	return nil
}
