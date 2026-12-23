package components

import (
	"context"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// hostTarget is the selector of the screen that every action replaces.
const hostTarget = "#" + state.HostID

// permissionsTarget is the selector of the body that the actions of the permissions screen answer with.
const permissionsTarget = "#" + state.PermissionsBodyID

// permissionsPollSync is the sync of the poll: a poll is dropped while an answer is pending on the body, so it cannot morph
// back a state that an answer has just replaced.
const permissionsPollSync = "#" + state.PermissionsBodyID + ":drop"

// permissionsActionSync is the sync of each action: `this` is the button itself, so every answer is its own request and none
// waits behind another answer or behind the poll. A double click sends one request (drop ignores the second). There is no
// queue: htmx drops a queued request whose button has left the DOM and never starts the rest of the queue.
const permissionsActionSync = "this:drop"

// decisionVals is the hx-vals of an answer button: the decision the server reads, carried by the button itself. The
// decisions are fixed literals of the screen, so the JSON needs no escaping.
func decisionVals(decision string) string {
	return `{"decision":"` + decision + `"}`
}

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
