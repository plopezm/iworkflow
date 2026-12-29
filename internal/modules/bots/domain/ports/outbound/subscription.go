package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// SubscriptionLogins drives the browser sign-in of the vendor CLIs that subscription providers use. The adapter owns the
// processes; the use cases decide when to start one. Probe never reads or returns a token.
type SubscriptionLogins interface {
	// Probe reports whether the CLI of the kind holds a login. It fails with ErrCLINotInstalled when the CLI is missing,
	// and with ErrSessionUnreadable when its status cannot be read.
	Probe(ctx context.Context, kind models.ProviderKind) (bool, error)
	// Start runs the sign-in of the kind. It fails with ErrLoginInProgress while one runs, and with ErrCLINotInstalled.
	Start(ctx context.Context, kind models.ProviderKind) error
	// Pending reports the sign-in of the kind: whether one runs, its link and whether it waits for a code, and whether
	// the last one failed.
	Pending(kind models.ProviderKind) LoginSnapshot
	// Cancel ends the sign-in of the kind. It fails with ErrLoginNotPending when none runs.
	Cancel(kind models.ProviderKind) error
	// SubmitCode sends a code pasted by the user. It fails with ErrCodeNotAccepted or ErrLoginNotPending.
	SubmitCode(kind models.ProviderKind, code string) error
}

// LoginSnapshot is the state of one sign-in as the adapter reports it.
type LoginSnapshot struct {
	Active      bool
	URL         string
	AcceptsCode bool
	Failed      bool
}
