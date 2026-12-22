package components

import (
	"context"
	"strings"

	"github.com/a-h/templ"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// botsListTarget is the selector of the list screen, which every list action replaces.
var botsListTarget = hostSelector(state.BotsListHostID)

// hostSelector is the selector of a screen element. Ids are safe names (see state), so they need no escaping.
func hostSelector(id string) string { return "#" + id }

// detailHost is the selector of the detail screen of one bot.
func detailHost(botID string) string { return hostSelector(state.BotDetailHostID(botID)) }

// memoryHost is the selector of the memory screen of one bot.
func memoryHost(botID string) string { return hostSelector(state.BotMemoryHostID(botID)) }

// skillsHost is the selector of the skills screen of one bot.
func skillsHost(botID string) string { return hostSelector(state.BotSkillsHostID(botID)) }

// providerChoices are the providers a select offers, in the order the screen lists them.
func providerChoices(providers []state.ProviderOption) []ui.FormOption {
	choices := make([]ui.FormOption, 0, len(providers))
	for _, provider := range providers {
		choices = append(choices, ui.FormOption{Value: provider.ID, Label: provider.Name})
	}
	return choices
}

// effortChoices are the reasoning efforts a bot can ask of its model; an empty choice leaves the provider default.
func effortChoices(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "low", Label: msgEffortLow.T(ctx)},
		{Value: "medium", Label: msgEffortMedium.T(ctx)},
		{Value: "high", Label: msgEffortHigh.T(ctx)},
	}
}

// statusChoices are the two states of a bot.
func statusChoices(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "active", Label: msgStatusActive.T(ctx)},
		{Value: "paused", Label: msgStatusPaused.T(ctx)},
	}
}

// statusValue is the value of the status select for a paused flag.
func statusValue(paused bool) string {
	if paused {
		return "paused"
	}
	return "active"
}

// modelLabel names a model with its provider, as the lists show it.
func modelLabel(provider string, model string) string {
	if provider == "" {
		return model
	}
	return provider + " · " + model
}

// skillKindText is the label of a skill kind.
func skillKindText(ctx context.Context, kind string) string {
	if kind == "script" {
		return msgSkillKindScript.T(ctx)
	}
	return msgSkillKindMarkdown.T(ctx)
}

// skillNameAttrs makes the name of a stored skill read-only: its name is its identity, so it cannot change.
func skillNameAttrs(form state.SkillForm) templ.Attributes {
	if form.Original == "" {
		return nil
	}
	return templ.Attributes{"readonly": "readonly"}
}

// joinNames lists names for a line of text.
func joinNames(names []string) string { return strings.Join(names, ", ") }
