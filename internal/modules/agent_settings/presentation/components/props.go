// Package components holds the templ components of the agent settings module. They render the
// props they receive and contain no logic: the state package builds the props, and every text in
// them is already translated.
package components

import "iworkflow/internal/core/components"

// Element ids the htmx requests swap into. They are part of the contract with the handlers.
const (
	// BarID is the root of the agent settings bar.
	BarID = "agent-settings-bar"
	// SettingsChangedNotice is the name of the live-stream notice that tells a page to refresh its bar.
	SettingsChangedNotice = "agent-settings"
	// LimitsID is the root of the resource limits card.
	LimitsID = "agent-settings-limits"
	// RuntimeCardID is the root of the agent card of the settings screen.
	RuntimeCardID = "agent-runtime-card"
)

// BarSlot is one selector of the bar. Err, when set, replaces the selector with the error text
// (only that selector failed to load its options). Loading, when set, replaces the selector with the
// loading text while its options are still being listed; the bar then polls itself until they arrive.
type BarSlot struct {
	Select  components.OptionSelectProps
	Err     string
	Loading string
}

// AgentSettingsBarProps configures the agent settings bar: the agent implementation, the model, the
// reasoning level and the profile of the next tasks.
//
// Error is set when the stored settings cannot be read; the bar then shows only that error.
// Tooltip is the translated hover text of the bar.
//
// ModelsRefresh shows the row with the manual refresh button (RefreshLabel is its text). ModelsNotice, when
// set, is the discreet line of that row: the last refresh failed and the stored list is still offered.
type AgentSettingsBarProps struct {
	Runtime        BarSlot
	Model          BarSlot
	Thinking       BarSlot
	Profile        BarSlot
	ShowProfile    bool
	ActiveRuntime  string
	ActiveModel    string
	ActiveThinking string
	ActiveProfile  string
	StatusTitle    string
	Error          string
	Tooltip        string
	ModelsRefresh  bool
	ModelsNotice   string
	RefreshLabel   string
}

// ResourceLimitsProps configures the card with the RAM and CPU caps of each task's agent.
//
// Loaded is false when the stored settings could not be read; the card then shows only Error. When
// it is true, MemoryMB and CPUPercent are the form text of each cap ("" means no limit) and Enabled
// is the state of the master switch: while it is off both inputs are disabled. Notice reports a
// failed change and is shown above the controls, which keep the stored values. Every text is
// translated by the state package.
type ResourceLimitsProps struct {
	Loaded      bool
	MemoryMB    string
	CPUPercent  string
	Enabled     bool
	Title       string
	Help        string
	Switch      string
	NoLimitText string
	Error       string
	Notice      string
}

// RuntimeCardProps configures the card of the settings screen that picks the agent and rescans the installed ones.
//
// Loaded is false when the stored settings could not be read; the card then shows only Error. Select is the agent
// selector, whose empty choice is "Choose an agent". Notice reports a failed change. Every text is translated by the
// state package.
type RuntimeCardProps struct {
	Loaded      bool
	Title       string
	Help        string
	Select      components.OptionSelectProps
	Installed   string
	RescanLabel string
	Error       string
	Notice      string
}
