//go:build !linux && !race

package doctext

// limitAddressSpace: no data limit on this platform; watchMemory covers the child.
func limitAddressSpace() {}
