package models

// SubscriptionState is the state of the CLI sign-in of an agent runtime that has a subscription, as the screens show it.
type SubscriptionState string

// The states of a subscription sign-in. The values are the names the screens use.
const (
	SubscriptionConnected    SubscriptionState = "connected"
	SubscriptionNotConnected SubscriptionState = "not_connected"
	SubscriptionSigningIn    SubscriptionState = "signing_in"
	SubscriptionFailed       SubscriptionState = "failed"
	SubscriptionNotInstalled SubscriptionState = "not_installed"
)

// SubscriptionSession is the sign-in of a runtime as the agent settings show it: its state, and while it runs the link the
// CLI printed and whether it takes a pasted code. The account and the tokens of the CLI are never part of it.
type SubscriptionSession struct {
	Runtime     AgentRuntime
	State       SubscriptionState
	URL         string
	AcceptsCode bool
	Failure     string
}

// HasSubscriptionLogin reports whether the runtime signs in through its own CLI: Claude Code and Codex do.
func (r AgentRuntime) HasSubscriptionLogin() bool {
	return r == RuntimeClaude || r == RuntimeCodex
}
