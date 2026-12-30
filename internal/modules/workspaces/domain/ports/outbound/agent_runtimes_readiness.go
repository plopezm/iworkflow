package outbound

import "context"

// AgentRuntimesReadiness tells whether the installed agents can be listed without waiting.
type AgentRuntimesReadiness interface {
	Ready(ctx context.Context) bool
}
