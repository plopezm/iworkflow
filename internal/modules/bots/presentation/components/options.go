package components

import (
	"context"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// hostTarget is the selector of the screen that every action replaces.
const hostTarget = "#" + state.HostID

// permissionsTarget is the selector of the container that the actions of the permissions screen refresh.
const permissionsTarget = "#" + state.PermissionsHostID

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
	case state.NoticePermissionDecided, state.NoticePermissionRevoked:
		return permissionNotice(ctx, notice)
	case state.NoticeWebSaved, state.NoticeWebDeleted, state.NoticeExceptionAdded, state.NoticeExceptionDeleted:
		return webNotice(ctx, notice)
	case state.NoticeBotCreated:
		return msgBotCreated.T(ctx)
	case state.NoticeBotSaved:
		return msgBotSaved.T(ctx)
	case state.NoticeBotDeleted:
		return msgBotDeleted.T(ctx)
	case state.NoticeMemorySaved:
		return msgMemorySaved.T(ctx)
	case state.NoticeMemorySavedLexical:
		return msgMemorySavedLexical.T(ctx)
	case state.NoticeMemoryDeleted:
		return msgMemoryDeleted.T(ctx)
	case state.NoticeSkillSaved:
		return msgSkillSaved.T(ctx)
	case state.NoticeSkillDeleted:
		return msgSkillDeleted.T(ctx)
	default:
		return ""
	}
}

// ProvidersTabTitle is the title of the providers tab.
func ProvidersTabTitle(ctx context.Context) string { return msgTabProviders.T(ctx) }
