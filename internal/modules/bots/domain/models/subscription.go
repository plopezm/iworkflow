package models

// SubscriptionState is what the screens show of the CLI session of a subscription provider.
type SubscriptionState string

const (
	// SubscriptionConnected means the CLI holds a login.
	SubscriptionConnected SubscriptionState = "connected"
	// SubscriptionNotConnected means the CLI holds no login and no sign-in is running.
	SubscriptionNotConnected SubscriptionState = "not_connected"
	// SubscriptionSigningIn means a sign-in of the CLI is running now.
	SubscriptionSigningIn SubscriptionState = "signing_in"
	// SubscriptionFailed means the last sign-in failed or timed out, and no login is held.
	SubscriptionFailed SubscriptionState = "failed"
	// SubscriptionNotInstalled means the CLI is not on this machine.
	SubscriptionNotInstalled SubscriptionState = "not_installed"
)

// SubscriptionSession is the CLI session of a subscription provider. URL is the authorization link the CLI printed, and
// AcceptsCode says the CLI waits for a code pasted from the browser. Neither is ever logged or stored.
type SubscriptionSession struct {
	State       SubscriptionState
	URL         string
	AcceptsCode bool
}

// IsSubscription reports whether a provider kind signs in through a vendor CLI instead of a stored secret. Such a kind
// stores no secret and no base URL.
func IsSubscription(kind ProviderKind) bool {
	return kind == KindClaudeCode || kind == KindCodex
}
