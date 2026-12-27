package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/modules/bots/presentation/state"
)

// searchConsentWaitTrigger is what the waiting slot listens for: the mode prompt answered (the dialog waits for it), or an agent
// chosen (the mode prompt then comes, and is answered after it).
const searchConsentWaitTrigger = state.FirstRunAnsweredEvent + " from:body, " + state.AgentChosenEvent + " from:body"

// searchConsentAnswerAttrs posts the answer of one button. The answer is an empty body, which removes the dialog, and it is
// stored whichever button is pressed.
func searchConsentAnswerAttrs(enabled bool) templ.Attributes {
	value := "0"
	if enabled {
		value = "1"
	}
	return templ.Attributes{
		"hx-post":         state.SearchConsentPath,
		"hx-vals":         `{"enabled":"` + value + `"}`,
		"hx-target":       "#" + state.SearchConsentID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}
