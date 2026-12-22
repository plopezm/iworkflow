package components

import (
	"context"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// hostTarget is the selector of the screen that every action replaces.
const hostTarget = "#" + state.HostID

// kindOptions are the protocols a provider can speak, in display order.
func kindOptions(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "openai", Label: msgKindOpenAI.T(ctx)},
		{Value: "anthropic", Label: msgKindAnthropic.T(ctx)},
		{Value: "claude-code", Label: msgKindClaudeCode.T(ctx)},
	}
}

// credentialOptions are the kinds of secret a provider can carry.
func credentialOptions(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "api_key", Label: msgCredAPIKey.T(ctx)},
		{Value: "token", Label: msgCredToken.T(ctx)},
	}
}

// noticeText is the confirmation of an action.
func noticeText(ctx context.Context, notice state.Notice) string {
	switch notice {
	case state.NoticeProviderSaved:
		return msgProviderSaved.T(ctx)
	case state.NoticeProviderDeleted:
		return msgProviderDeleted.T(ctx)
	default:
		return ""
	}
}

// ProvidersTabTitle is the title of the providers tab.
func ProvidersTabTitle(ctx context.Context) string { return msgTabProviders.T(ctx) }
