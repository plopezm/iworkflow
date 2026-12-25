package app

import (
	"net/netip"

	"iworkflow/internal/core/listen"
)

// botAppAddresses returns the addresses the app listens on: its listen address and, when TLS is on, the same host on the TLS
// port. A remote MCP server may not reach any of them (see the MCP client). An address that is not set is left out.
func botAppAddresses(info listen.Info) []netip.AddrPort {
	var addrs []netip.AddrPort
	if info.Addr.IsValid() {
		addrs = append(addrs, info.Addr)
	}
	if info.Addr.IsValid() && info.TLSPort != 0 {
		addrs = append(addrs, netip.AddrPortFrom(info.Addr.Addr(), info.TLSPort))
	}
	return addrs
}
