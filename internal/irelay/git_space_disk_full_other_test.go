//go:build !linux && !darwin && !windows

package irelay

// diskFullError reports that disk-full errors are not mapped on this platform, so the test that needs one is skipped.
func diskFullError() error {
	return nil
}
