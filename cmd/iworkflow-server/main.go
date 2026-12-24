// Command iworkflow-server starts the iworkflow web server without the desktop shell. It serves the same web UI as
// iworkflow and never opens a browser: reach it from other devices with --addr and the access token it logs. The
// start-up lives in internal/serverboot, shared with cmd/iworkflow.
package main

import (
	"os"

	"iworkflow/internal/serverboot"
)

// version is stamped at build time (-ldflags "-X main.version=...") from electron/package.json.
var version string = "dev"

func main() {
	os.Exit(serverboot.Main(serverboot.Program{Name: "iworkflow-server", Version: version}, os.Args[1:], os.Stdin))
}
