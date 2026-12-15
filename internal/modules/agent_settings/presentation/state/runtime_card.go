package state

import (
	"context"
	"strings"

	"iworkflow/internal/core/components"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound/dto"
	presentation "iworkflow/internal/modules/agent_settings/presentation/components"
)

// RuntimeCardData is what the agent card handler read.
//
// Err is the message of a failed read of the stored settings: the card then shows only that error. Notice is the
// message of a failed change: the card keeps the stored value and shows the notice.
type RuntimeCardData struct {
	Settings dto.AgentSettingsDTO
	Runtimes []string // installed runtimes, in selector order
	Err      string
	Notice   string
}

// RuntimeCard builds the props of the agent card of the settings screen.
func RuntimeCard(ctx context.Context, data RuntimeCardData) presentation.RuntimeCardProps {
	props := presentation.RuntimeCardProps{
		Title:       msgAgent.T(ctx),
		Help:        msgRuntimeCardHelp.T(ctx),
		RescanLabel: msgRescan.T(ctx),
		Notice:      data.Notice,
	}
	if data.Err != "" {
		props.Error = data.Err
		return props
	}
	props.Loaded = true
	options := make([]components.SelectOption, 0, len(data.Runtimes))
	for _, id := range data.Runtimes {
		options = append(options, components.SelectOption{Value: id, Label: id})
	}
	props.Select = components.OptionSelectProps{
		Label:        msgAgent.T(ctx),
		Value:        stringOrEmpty(data.Settings.Runtime),
		DefaultLabel: msgChooseAgent.T(ctx),
		Options:      options,
		Icon:         IconRuntime,
		Class:        "select-pill-compact min-w-0",
		Attrs:        cardChangeAttrs(),
	}
	if len(data.Runtimes) == 0 {
		props.Installed = msgNoAgentsDetected.T(ctx)
	} else {
		props.Installed = msgInstalledAgents.T(ctx) + ": " + strings.Join(data.Runtimes, ", ")
	}
	return props
}
