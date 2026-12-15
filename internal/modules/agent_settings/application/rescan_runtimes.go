package application

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// RescanRuntimes makes the next listing of runtimes reflect the machine as it is now, not as it was when
// the answers were cached.
type RescanRuntimes struct {
	scanner outbound.RuntimeRescanPort
}

// NewRescanRuntimes builds the use case.
func NewRescanRuntimes(scanner outbound.RuntimeRescanPort) *RescanRuntimes {
	return &RescanRuntimes{scanner: scanner}
}

// Execute probes every runtime again and returns when the probes finish or ctx ends.
func (u *RescanRuntimes) Execute(ctx context.Context) {
	u.scanner.Rescan(ctx)
}
