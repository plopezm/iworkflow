// Command iworkflow starts the iworkflow web server for the desktop shell, which opens the browser once it listens. The
// start-up itself lives in internal/serverboot, shared with cmd/iworkflow-server.
package main

import (
	"os"

	"iworkflow/internal/serverboot"
)

// version is stamped at build time (-ldflags "-X main.version=...") from electron/package.json.
var version string = "dev"

func main() {
	os.Exit(serverboot.Main(serverboot.Program{Name: "iworkflow", Version: version, OpensBrowser: true}, os.Args[1:], os.Stdin))
}
