package serverboot

import (
	"io"

	"iworkflow/internal/core/sidechannel"
)

// runSideChannel is the hidden hook command: `iworkflow side-channel claude --events <file>` reads one Claude Code
// hook input on stdin and appends the events it translates. It runs before any server start-up and writes nothing
// to stdout or stderr. A hook must never break Claude, so every outcome exits 0.
func runSideChannel(args []string, stdin io.Reader) int {
	if len(args) != 3 || args[0] != sidechannel.ClaudeTarget || args[1] != sidechannel.EventsFlag || args[2] == "" {
		return 0
	}
	// The error is dropped on purpose: a failed append only loses one lifecycle event, and Claude must keep going.
	_ = sidechannel.RunHook(stdin, args[2])
	return 0
}
