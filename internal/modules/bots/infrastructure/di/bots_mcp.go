package di

import "net/netip"

// WithAppAddresses gives the app's own addresses (its listen address and its TLS port). A remote MCP server may not be one of
// them: the bot would reach the app itself. The composition root (internal/app) passes them; without it no address is refused
// on that account.
func WithAppAddresses(addrs ...netip.AddrPort) ModuleOption {
	return func(s *moduleSettings) { s.appAddrs = append(s.appAddrs, addrs...) }
}
