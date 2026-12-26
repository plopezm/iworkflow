package searxng

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// watchdogFile is the python that runs SearXNG and pip: it ends them when the app's pipe closes (see watchdog.py).
const watchdogFile = "watchdog.py"

// lockFile is the hashed lock written next to each installation (see requirements.lock for how it is made).
const lockFile = "requirements.lock"

//go:embed watchdog.py
var watchdogScript []byte

// requirementsLock pins every transitive dependency of the release's requirements.txt, with hashes for every platform.
//
//go:embed requirements.lock
var requirementsLock []byte

// writeWatchdog writes the watchdog into folder and returns its path. It is rewritten on every launch, so it always matches
// the binary.
func writeWatchdog(folder string) (string, error) {
	script := filepath.Join(folder, watchdogFile)
	if err := os.WriteFile(script, watchdogScript, 0o600); err != nil {
		return "", fmt.Errorf("write the watchdog: %w", err)
	}
	return script, nil
}

// watchedArgs is a command run under the watchdog: the script, then the app's pid, which the watchdog waits on where it
// cannot read the pipe (Windows), then the command itself.
func watchedArgs(script string, args ...string) []string {
	return append([]string{script, "--parent", strconv.Itoa(os.Getpid())}, args...)
}
