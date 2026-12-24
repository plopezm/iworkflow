package components

import "iworkflow/internal/modules/bots/presentation/state"

// executionsRefreshTrigger is the trigger of the run history: a fetch every five seconds while the tab is shown and no fetch
// is in flight. A dock tab that is hidden keeps its place and does not fetch.
const executionsRefreshTrigger = "every 5s [!document.hidden && this.offsetParent !== null && !this.classList.contains('htmx-request')]"

// schedulesHost is the selector of the schedules screen. Every action replaces it with the whole screen.
func schedulesHost(botID string) string { return "#" + state.BotSchedulesHostID(botID) }
