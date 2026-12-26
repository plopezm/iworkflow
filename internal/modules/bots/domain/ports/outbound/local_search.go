package outbound

import "context"

// LocalSearchPhase is where the search instance the app manages stands.
type LocalSearchPhase string

// The phases of the managed search instance.
const (
	// LocalSearchOff: nothing needs it (no active bot with the web toolset, or a provider is saved).
	LocalSearchOff LocalSearchPhase = "off"
	// LocalSearchDisabled: the app was started with the managed instance turned off.
	LocalSearchDisabled   LocalSearchPhase = "disabled"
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
