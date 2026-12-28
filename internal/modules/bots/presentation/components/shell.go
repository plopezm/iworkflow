package components

import (
	"context"
	"strconv"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/bots/presentation/state"
)

// tabClass is the class of a tab button: selected when it is the open one.
func tabClass(selected bool) string {
	if selected {
		return "tab tab-selected"
	}
	return "tab"
}

// ariaCurrent is the aria-current value of a tab button: "true" on the open one.
func ariaCurrent(selected bool) string {
	if selected {
		return "true"
	}
	return "false"
}

// sectionLabel is the label of a global section. The permissions label carries the number of open requests, and none when
// there are none.
func sectionLabel(ctx context.Context, section state.Section, pending int) string {
	switch section {
	case state.SectionProviders:
		return msgTabProviders.T(ctx)
	case state.SectionPermissions:
		if pending > 0 {
			return msgTabPermissions.T(ctx) + " (" + strconv.Itoa(pending) + ")"
		}
		return msgTabPermissions.T(ctx)
	case state.SectionWeb:
		return msgTabWebSearch.T(ctx)
	default:
		return msgMyBots.T(ctx)
	}
}

// botTabLabel is the label of one tab of a bot.
func botTabLabel(ctx context.Context, tab state.BotTab) string {
	switch tab {
	case state.BotTabKnowledge:
		return msgBotTabKnowledge.T(ctx)
	case state.BotTabAutomations:
		return msgBotTabAutomations.T(ctx)
	case state.BotTabConnections:
		return msgBotTabConnections.T(ctx)
	case state.BotTabHistory:
		return msgBotTabHistory.T(ctx)
	case state.BotTabSettings:
		return msgBotTabSettings.T(ctx)
	default:
		return msgLinkChat.T(ctx)
	}
}

// botHeaderAttrs marks the header as an out-of-band answer, which morphs it into the page where it is shown.
func botHeaderAttrs(oob bool) templ.Attributes {
	if !oob {
		return nil
	}
	return templ.Attributes{"hx-swap-oob": "morph"}
}
