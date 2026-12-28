//go:build linux && !race

package doctext

import "golang.org/x/sys/unix"

// limitAddressSpace caps the child's data segment, so the kernel refuses a runaway allocation.
func limitAddressSpace() {
	_ = unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: childMemory, Max: childMemory}) // the watchdog covers a failure
}
