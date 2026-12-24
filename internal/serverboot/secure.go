package serverboot

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"time"

	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/tlsx"
)

// secureServer is the HTTPS listener of the server; it replaces the plain HTTP one.
type secureServer struct {
	addr   netip.AddrPort
	port   uint16
	config *tls.Config
	bind   func(ctx context.Context, addr string) (net.Listener, error)
}

// secureListener prepares the HTTPS listener from the environment, or returns nil when IWF_TLS=off. It listens on
// the host of the listen address, on the port IWF_TLS_PORT or the listen port.
func secureListener(ctx context.Context, getenv func(string) string, dataDir string, listenAddr netip.AddrPort, bind bindFunc) (*secureServer, error) {
	hosts := []string{}
	if ip, ok := listen.LocalNetworkIP(ctx); ok {
		hosts = append(hosts, ip.String())
	}
	config, err := tlsx.Config(getenv, filepath.Join(dataDir, "tls"), hosts, time.Now())
	if err != nil {
		return nil, fmt.Errorf("configure TLS: %w", err)
	}
	if config == nil {
		return nil, nil
	}
	port, err := tlsx.ResolvePort(getenv, listenAddr.Port())
	if err != nil {
		return nil, fmt.Errorf("configure TLS: %w", err)
	}
	return &secureServer{addr: netip.AddrPortFrom(listenAddr.Addr(), port), port: port, config: config, bind: bind}, nil
}

// listen binds addr and wraps it with TLS. It is a bindFunc.
func (s *secureServer) listen(ctx context.Context, addr string) (net.Listener, error) {
	listener, err := s.bind(ctx, addr)
	if err != nil {
		return nil, fmt.Errorf("bind %s: %w", addr, err)
	}
	return tls.NewListener(listener, s.config), nil
}
