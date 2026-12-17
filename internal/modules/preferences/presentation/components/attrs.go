package components

import (
	"encoding/json"
	"strconv"

	"github.com/a-h/templ"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/preferences/presentation/state"
)

// Routes of the network access card. The handlers mount these exact paths.
const (
	networkPath       = "/preferences/network"
	networkTargetPath = "/preferences/network/target"
	portPath          = "/preferences/port"
	addressPath       = "/preferences/network/address"
	requireTokenPath  = "/preferences/require-token"
	regeneratePath    = "/preferences/token/regenerate"
	restartPath       = "/preferences/restart"
	// cardID is the swap target: every action replaces the whole card.
	cardID = "network-access"
	// targetID is the swap target of the interface selector.
	targetID = "network-target"
	// restartPollInterval is how often a restarting card asks whether the server is back.
	restartPollInterval = "every 2s"
)

// postValues is the hx-vals JSON that sends one named form value.
func postValues(name string, value bool) string {
	encoded, err := json.Marshal(map[string]string{name: strconv.FormatBool(value)})
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// networkRootAttrs makes a restarting card poll until the server answers again. Other cards need
// no polling.
func networkRootAttrs(view state.NetworkAccessView) templ.Attributes {
	if !view.Restarting {
		return nil
	}
	return templ.Attributes{
		"hx-get":     networkPath,
		"hx-trigger": restartPollInterval,
		"hx-swap":    "outerHTML",
	}
}

// actionAttrs are the htmx attributes of a control that replaces the whole card. The button is
// disabled while its request is in flight so a double click sends one request.
func actionAttrs(path string) templ.Attributes {
	return templ.Attributes{
		"hx-post":         path,
		"hx-target":       "#" + cardID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}

// allInterfacesAddress is the selector value that binds every IPv4 interface.
const allInterfacesAddress = models.AllInterfaces

// addressSelectAttrs saves the bind address as soon as the select changes and swaps the whole card, so the
// restart notice appears.
func addressSelectAttrs() templ.Attributes {
	return templ.Attributes{
		"hx-post":    addressPath,
		"hx-trigger": "change",
		"hx-target":  "#" + cardID,
		"hx-swap":    "outerHTML",
	}
}

// selectedTarget returns the link shown under the selector: the saved interface, or the preferred one while
// every interface is chosen. nil when none was detected.
func selectedTarget(view state.NetworkAccessView) *dto.AccessTargetDTO {
	target, ok := view.SelectedTarget(view.Access.ConfiguredAddress)
	if !ok {
		return nil
	}
	return &target
}

// Routes of the terminal shell card. The handlers mount these exact paths.
const (
	terminalShellPath      = "/preferences/terminal-shell"
	terminalShellPickPath  = "/preferences/terminal-shell/pick"
	terminalShellResetPath = "/preferences/terminal-shell/reset"
	// terminalShellID is the swap target: every action replaces the whole card.
	terminalShellID = "terminal-shell-card"
)

// terminalShellActionAttrs posts to path and swaps the whole card with the answer.
func terminalShellActionAttrs(path string) templ.Attributes {
	return templ.Attributes{
		"hx-post":         path,
		"hx-target":       "#" + terminalShellID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}

// Routes of the default agent mode card. The handlers mount this exact path.
const (
	agentModePath = "/preferences/agent-mode"
	// agentModeID is the swap target: saving replaces the whole card.
	agentModeID = "agent-mode-card"
)

// agentModeSelectAttrs saves the choice as soon as the select changes and swaps the whole card.
func agentModeSelectAttrs() templ.Attributes {
	return templ.Attributes{
		"hx-post":    agentModePath,
		"hx-trigger": "change",
		"hx-target":  "#" + agentModeID,
		"hx-swap":    "outerHTML",
	}
}

// agentModeLabel is the text of a mode in the select. The switch lists the domain constants, so a
// renamed or removed mode stops compiling here instead of showing the wrong option.
func agentModeLabel(mode models.DefaultAgentMode) i18n.Msg {
	switch mode {
	case models.DefaultAgentModeTerminal:
		return agentModeTerminal
	case models.DefaultAgentModeChat:
		return agentModeChat
	}
	return agentModeChat
}

// Routes and ids of the first-run agent mode prompt. The handlers mount the path.
const (
	agentModePromptPath = "/preferences/agent-mode/prompt"
	// agentModePromptID is the dialog; a choice replaces it, and an empty answer removes it.
	agentModePromptID = "agent-mode-prompt"
	// agentModePromptSlotID is the placeholder that asks for the dialog once the page is shown.
	agentModePromptSlotID = "agent-mode-prompt-slot"
)

// agentChosenEvent is sent by the agent prompt of the agent settings module (its AgentPromptChosenEvent) once an
// agent is stored. The waiting slot listens for it: the names must match.
const agentChosenEvent = "agent-chosen"

// agentModePromptChoiceAttrs posts the mode picked in the dialog and swaps the dialog with the answer.
func agentModePromptChoiceAttrs(mode models.DefaultAgentMode) templ.Attributes {
	return templ.Attributes{
		"hx-post":         agentModePromptPath,
		"hx-vals":         `{"mode":"` + mode.String() + `"}`,
		"hx-target":       "#" + agentModePromptID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}

// agentModeChoiceHelp is the one-line description of a mode in the dialog. Chat is the comfortable choice
// on a phone; the terminal is the agent's own interface, best with a keyboard.
func agentModeChoiceHelp(mode models.DefaultAgentMode) i18n.Msg {
	if mode == models.DefaultAgentModeTerminal {
		return agentModeTerminalPromptHelp
	}
	return agentModeChatPromptHelp
}
