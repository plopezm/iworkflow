//go:build unix

package guard

// SetFDDirsForTest replaces the directories sealInheritedFDs reads and returns the function that restores them.
func SetFDDirsForTest(dirs []string) func() {
	saved := fdDirs
	fdDirs = dirs
	return func() { fdDirs = saved }
}
