//go:build !linux

package doctext

// limitAddressSpace: no data limit on this platform; watchMemory covers the child.
func limitAddressSpace() {}
