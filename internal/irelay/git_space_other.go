//go:build !linux && !darwin && !windows

package irelay

// freeSpaceOf reports that the free space is unknown on platforms without a supported query.
func freeSpaceOf(string) (uint64, error) {
	return 0, errSpaceUnknown
}
