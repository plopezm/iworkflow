package models

import (
	"net/netip"
	"strings"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
)

// AllInterfaces is the address that makes the server listen on every IPv4 interface.
const AllInterfaces string = "0.0.0.0"

// ListenAddress is the IPv4 address the server binds to while network access is on. The zero value is
// every interface.
type ListenAddress struct {
	ip netip.Addr
}

// AllInterfacesAddress is the default: listen on every IPv4 interface, so any address of this machine works.
func AllInterfacesAddress() ListenAddress {
	return ListenAddress{ip: netip.IPv4Unspecified()}
}

// ParseListenAddress parses a stored or submitted IPv4 literal. Loopback and IPv6 are rejected: loopback
// would not be reachable from other devices, and the server listens on IPv4 only.
func ParseListenAddress(raw string) (ListenAddress, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !ip.Is4() || ip.IsLoopback() || ip.IsMulticast() {
		return ListenAddress{}, &domainerrors.InvalidAddressError{Address: raw}
	}
	return ListenAddress{ip: ip}, nil
}

// String is the address in dotted form; the zero value is every interface.
func (a ListenAddress) String() string {
	if !a.ip.IsValid() {
		return AllInterfaces
	}
	return a.ip.String()
}

// Addr returns the address; the zero value is the unspecified IPv4 address.
func (a ListenAddress) Addr() netip.Addr {
	if !a.ip.IsValid() {
		return netip.IPv4Unspecified()
	}
	return a.ip
}
