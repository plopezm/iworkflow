package components

import (
	"encoding/json"

	"github.com/a-h/templ"
)

// agentPromptChoiceAttrs posts the agent picked in the dialog and swaps the dialog with the answer. The runtime is
// encoded as JSON, so the value is always a well-formed form field.
func agentPromptChoiceAttrs(runtime string) templ.Attributes {
	encoded, err := json.Marshal(map[string]string{"runtime": runtime})
	if err != nil {
		encoded = []byte("{}")
	}
	return templ.Attributes{
		"hx-post":         AgentPromptPath,
		"hx-vals":         string(encoded),
		"hx-target":       "#" + AgentPromptID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}
