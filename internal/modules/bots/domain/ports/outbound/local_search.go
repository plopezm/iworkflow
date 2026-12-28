package outbound

import "context"

// LocalSearchPhase is where the search instance the app manages stands.
type LocalSearchPhase string

// The phases of the managed search instance.
const (
	// LocalSearchOff: nothing needs it (no active bot with the web toolset, or a provider is saved).
	LocalSearchOff LocalSearchPhase = "off"
	// LocalSearchDisabled: the app was started with the managed instance turned off.
	LocalSearchDisabled LocalSearchPhase = "disabled"
	// LocalSearchNotEnabled: nothing is installed or started because the user has not said yes (unanswered or declined).
	LocalSearchNotEnabled LocalSearchPhase = "not_enabled"
	LocalSearchInstalling LocalSearchPhase = "installing"
	LocalSearchStarting   LocalSearchPhase = "starting"
	LocalSearchRunning    LocalSearchPhase = "running"
	LocalSearchFailed     LocalSearchPhase = "failed"
)

// LocalSearchStatus is the managed instance as the screen and web_search see it. URL is set only while running; Detail
// only after a failure.
type LocalSearchStatus struct {
	Phase  LocalSearchPhase
	URL    string
	Detail string
}

// LocalSearchState reports the managed instance.
type LocalSearchState interface {
	Status() LocalSearchStatus
}

// SearchConsentStore keeps the answer to the first-run question about the managed search instance. Nothing is installed
// or started without a yes.
type SearchConsentStore interface {
	// GetSearchConsent returns the stored answer; answered is false while nobody has answered.
	GetSearchConsent(ctx context.Context) (enabled bool, answered bool, err error)
	// SaveSearchConsent stores the answer, replacing an earlier one (the web search tab).
	SaveSearchConsent(ctx context.Context, enabled bool) error
	// ChooseSearchConsent stores the answer only when none is stored (the first-run dialog). It reports whether it stored it.
	ChooseSearchConsent(ctx context.Context, enabled bool) (bool, error)
}

// LocalSearchLog receives the failures of the managed instance, once per occurrence. The app writes them to its log.
type LocalSearchLog interface {
	// Failed reports an installation or start that failed.
	Failed(err error)
	// Exited reports an instance that exited by itself.
	Exited(err error)
}

// LocalSearchLogTailer is implemented by a process that keeps its server log. The tail of that log says why the instance
// exited, so the failure that is logged carries it. A process without it is logged with its exit alone.
type LocalSearchLogTailer interface {
	LogTail() string
}

// LocalSearchEngine installs and launches the managed search instance.
type LocalSearchEngine interface {
	// Install makes the instance available on disk; with it already there it does nothing.
	Install(ctx context.Context) error
	// Start launches it and returns once it answers. The process outlives ctx: the caller ends it with Stop.
	Start(ctx context.Context) (LocalSearchProcess, error)
}

// LocalSearchProcess is a running search instance.
type LocalSearchProcess interface {
	// URL is the loopback address it listens on.
	URL() string
	// Done is closed when the process has exited.
	Done() <-chan struct{}
	// Stop kills the process and waits for it. It is safe on an exited process.
	Stop()
}
