//go:build !linux && !darwin

package guard

// platformSandboxes has no operating-system sandbox on this platform, so every command needs a grant.
func platformSandboxes() []Sandbox {
	return nil
}
