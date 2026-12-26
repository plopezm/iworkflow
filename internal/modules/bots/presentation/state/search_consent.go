package state

// The first-run dialog that asks whether the managed search instance may be installed. It loads once the page is shown, after
// the language, agent and mode questions, and an answer removes it.
const (
	// SearchConsentPromptPath answers the dialog, or the waiting slot while an earlier question is open.
	SearchConsentPromptPath = "/bots/search-consent/prompt"
	// SearchConsentPath stores the answer; enabled is "1" or "0".
	SearchConsentPath = "/bots/search-consent"
	// SearchConsentSlotID is the placeholder that asks for the dialog; SearchConsentID is the dialog itself.
	SearchConsentSlotID = "bots-search-consent-slot"
	SearchConsentID     = "bots-search-consent"
	// FirstRunAnsweredEvent is sent on the body once the mode prompt is answered (web/static/js/first_run.js). The dialog
	// that waits for the mode listens for it.
	FirstRunAnsweredEvent = "iw:first-run-answered"
	// AgentChosenEvent is sent with the answer that stores an agent (the agent settings module names it the same way).
	AgentChosenEvent = "agent-chosen"
)
