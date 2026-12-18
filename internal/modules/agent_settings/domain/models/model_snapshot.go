package models

import "time"

// ModelSnapshot is the last good model list of a runtime, as stored by the background probe. A failed refresh keeps
// the list and only records the error, so a runtime can have models and an error at once.
type ModelSnapshot struct {
	Runtime AgentRuntime
	Models  []ModelRef
	// Bin is the executable that produced Models; a different binary makes the list stale.
	Bin string
	// FetchedAt is when Models were obtained; zero when no refresh has succeeded yet.
	FetchedAt time.Time
	// LastError is the message of the latest failed refresh, empty after a successful one.
	LastError   string
	LastErrorAt time.Time
}

// HasModels reports whether a refresh has ever succeeded.
func (s ModelSnapshot) HasModels() bool {
	return !s.FetchedAt.IsZero()
}

// ModelListing is a fresh answer of an agent executable: its models and the executable that produced them.
type ModelListing struct {
	Models []ModelRef
	Bin    string
}
