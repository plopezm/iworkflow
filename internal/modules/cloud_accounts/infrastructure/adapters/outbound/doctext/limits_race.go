//go:build race

package doctext

// limitAddressSpace does nothing in a race-instrumented build. The race runtime maps its shadow memory beyond the data limit, so
// the limit would make the child abort with the race runtime's own exit code instead of the parser's verdict. The watchdog still
// ends a child that maps too much memory.
func limitAddressSpace() {}
