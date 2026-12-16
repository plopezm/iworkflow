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

// NewHandler is the node's HTTP surface. For now it answers the handshake only; later tasks add the channels under
// relayproto.BasePath.
func NewHandler(identity relayproto.Identity) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(relayproto.HelloPath, relayproto.HelloHandler(identity))
	return mux
}

// Serve validates cfg, loads or creates the node identity, listens on cfg.Listen and serves until ctx is cancelled.
// A cancelled context is a clean stop and returns nil.
func Serve(ctx context.Context, cfg Config, logger *slog.Logger) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid irelay configuration: %w", err)
	}
	identity, err := LoadIdentity(cfg.DataDir, cfg.Name, time.Now())
	if err != nil {
		return err
	}
	ln, err := Listen(ctx, cfg.Listen)
	if err != nil {
		return err
	}
	return ServeListener(ctx, ln, identity, cfg.MasterFingerprint, logger)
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

// ServeListener serves the node on an existing listener, accepting only the master whose fingerprint is given. It
// owns the serve goroutine and always waits for it before returning, so nothing outlives the call.
func ServeListener(ctx context.Context, ln net.Listener, identity relayproto.Identity, masterFingerprint string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	tlsConfig := relayproto.ServerTLS(identity, masterFingerprint)
	srv := &http.Server{
		Handler:           NewHandler(identity),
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
