package outbound

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// LoginProgress is what the sign-in of a CLI shows while it runs or once it ended.
type LoginProgress struct {
	// Active says a sign-in runs for the runtime.
	Active bool
	// URL is the authorization link the CLI printed, empty until it prints one.
	URL string
	// AcceptsCode says the CLI waits for a pasted code now.
	AcceptsCode bool
	// Failed says the last sign-in ended with an error or timed out.
	Failed bool
}

// SubscriptionSessionPort runs the CLI sign-in of a runtime that has a subscription. The adapter owns the processes: at most
// one sign-in per CLI, and each ends on cancel, on timeout or on shutdown.
type SubscriptionSessionPort interface {
	// Probe reports whether the CLI of the runtime is signed in. It returns an error wrapping ErrCLINotInstalled when the
	// CLI is not on this machine, and ErrSessionUnreadable when its answer cannot be read.
	Probe(ctx context.Context, runtime models.AgentRuntime) (bool, error)
	// Start runs the sign-in of the runtime.
	Start(ctx context.Context, runtime models.AgentRuntime) error
	// Progress reports the sign-in of the runtime.
	Progress(runtime models.AgentRuntime) LoginProgress
	// Cancel ends the sign-in of the runtime.
	Cancel(runtime models.AgentRuntime) error
	// SubmitCode sends the code the user pasted to the sign-in of the runtime.
	SubmitCode(runtime models.AgentRuntime, code string) error
}
