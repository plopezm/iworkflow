package components

import (
	"context"

	"iworkflow/internal/modules/bots/presentation/state"
)

// sessionID is the id of the session fragment of one provider; the actions replace it by this id.
func sessionID(providerID string) string {
	return domID("provider-session", providerID)
}

// sessionTarget is the selector the actions of a session replace.
func sessionTarget(providerID string) string {
	return "#" + sessionID(providerID)
}

// sessionPollTrigger polls the session every 2 s, but only while a sign-in runs: the filter passes when the body carries the
// marker of a running sign-in. The filter must return a boolean (htmx ignores an element), hence the comparison. The listener
// itself never changes, so the timer is not lost between answers.
const sessionPollTrigger = "every 2s [this.querySelector('.session-signing-in') !== null]"

// providerIsSubscription says the kind signs in through a CLI (claude-code, codex), so the editor offers no credential field
// for it and its row shows no key.
func providerIsSubscription(kind string) bool {
	return kind == "claude-code" || kind == "codex"
}

// sessionText is the label of a session state.
func sessionText(ctx context.Context, sessionState string) string {
	switch sessionState {
	case state.SessionConnected:
		return msgSessionConnected.T(ctx)
	case state.SessionSigningIn:
		return msgSessionSigningIn.T(ctx)
	case state.SessionFailed:
		return msgSessionFailed.T(ctx)
	case state.SessionNotInstalled:
		return msgSessionNotInstalled.T(ctx)
	default:
		return msgSessionNotConnected.T(ctx)
	}
}

// signInText is the label of the button that starts a sign-in: again after a failure.
func signInText(ctx context.Context, sessionState string) string {
	if sessionState == state.SessionFailed {
		return msgSignInAgain.T(ctx)
	}
	return msgSignIn.T(ctx)
}
