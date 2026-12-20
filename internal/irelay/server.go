package irelay

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"iworkflow/internal/core/relayproto"
)

const (
	readHeaderTimeout time.Duration = 10 * time.Second
	idleTimeout       time.Duration = 2 * time.Minute
	shutdownTimeout   time.Duration = 5 * time.Second
)

// LoadIdentity returns the node certificate saved in dataDir, creating it on first use. The fingerprint stays the
// same across restarts, so the master keeps accepting the node.
func LoadIdentity(dataDir string, name string, now time.Time) (relayproto.Identity, error) {
	identity, err := relayproto.LoadOrCreateIdentity(dataDir, name, now)
	if err != nil {
		return relayproto.Identity{}, fmt.Errorf("load the node identity: %w", err)
	}
	return identity, nil
}

// NewHandler is the node's HTTP surface: the handshake, the code transfer routes under relayproto.GitBasePath, the
// terminal stream and the event stream, all of which work inside roots.
func NewHandler(identity relayproto.Identity, roots Roots, limits Limits, logger *slog.Logger) http.Handler {
	return NewHandlerWithEvents(identity, roots, limits, logger, NewEventHub())
}

// NewHandlerWithEvents is NewHandler with the hub the event stream reads from, so the producers of the node publish into
// the hub the master subscribes to.
func NewHandlerWithEvents(identity relayproto.Identity, roots Roots, limits Limits, logger *slog.Logger, hub *EventHub) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, relayproto.HelloHandler(identity))
	NewGitHandler(roots, limits, logger).Mount(mux)
	NewTerminalHandler(roots, logger).Mount(mux)
	mux.Handle("POST "+relayproto.EventsPath, relayproto.RequireVersion(http.HandlerFunc(hub.serve)))
	return mux
}

// Serve validates cfg, loads or creates the node identity, listens on cfg.Listen and serves until ctx is cancelled.
// A cancelled context is a clean stop and returns nil.
func Serve(ctx context.Context, cfg Config, logger *slog.Logger) error {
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
	return ServeListener(ctx, ln, identity, cfg.MasterFingerprint, roots, cfg.Limits, logger)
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
// requests may only touch the given roots. It owns the serve goroutine and always waits for it before returning, so
// nothing outlives the call.
func ServeListener(ctx context.Context, ln net.Listener, identity relayproto.Identity, masterFingerprint string, roots Roots, limits Limits, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	tlsConfig := relayproto.ServerTLS(identity, masterFingerprint)
	// There is no ReadTimeout on purpose: it would cap the whole upload and cut a long bundle that is still moving. The
	// body is bounded per read instead (see idleReader), and the idle timeout closes quiet keep-alive connections.
	srv := &http.Server{
		Handler:           NewHandler(identity, roots, limits, logger),
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
	logger.Info("irelay listening", "addr", ln.Addr().String(), "node", identity.Name, "fingerprint", identity.Fingerprint)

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
