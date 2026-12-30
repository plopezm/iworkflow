//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountShell registers the navigation endpoints of the shell. Each answers the whole shell with the tab it names open, so a
// navigation replaces the shell by morph and keeps its row and header.
//
//	GET /bots/section/{section}          a global section (bots, providers, permissions, web)
//	GET /bots/bot/{id}/tab/{tab}         one tab of a bot (chat, knowledge, automations, connections, history, settings)
func (h *Handlers) mountShell(r chi.Router) {
	r.Get("/bots/section/{section}", h.sectionRoute)
	r.Get("/bots/bot/{id}/tab/{tab}", h.botTabRoute)
}

// sectionPage is the shell of one global section, with that section open.
func (h *Handlers) sectionPage(ctx context.Context, section state.Section) templ.Component {
	return components.SectionScreen(state.SectionRow{Active: section, Pending: h.pendingPermissions(ctx)}, h.sectionBody(ctx, section))
}

// sectionBody is the panel of one global section.
func (h *Handlers) sectionBody(ctx context.Context, section state.Section) templ.Component {
	switch section {
	case state.SectionProviders:
		return components.Providers(h.providersScreen(ctx, state.ProvidersScreen{}))
	case state.SectionPermissions:
		return components.Permissions(h.permissionsScreen(ctx, state.PermissionsScreen{}))
	case state.SectionWeb:
		return components.WebSearch(h.webScreen(ctx, state.WebScreen{}, nil))
	default:
		return components.Bots(h.botsScreen(ctx, state.BotsScreen{}))
	}
}

// pendingPermissions counts the open permission requests the section row shows. A failed read counts none: the permissions
// section reports the failure itself.
func (h *Handlers) pendingPermissions(ctx context.Context) int {
	view, err := h.uc.ListPermissions.Execute(ctx)
	if err != nil {
		return 0
	}
	return len(view.Open)
}

// sectionRoute answers the shell with the section the path names; an unknown section is not found.
func (h *Handlers) sectionRoute(w http.ResponseWriter, r *http.Request) {
	section, ok := state.ParseSection(chi.URLParam(r, "section"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	web.Render(w, r, http.StatusOK, h.sectionPage(r.Context(), section))
}

// BotTabPage is the shell of one bot's screens with the tab open: its header, its tab row and the tab's panel. The dock routes
// of the bot render it, and so do the tab endpoints.
func (h *Handlers) BotTabPage(ctx context.Context, id string, tab state.BotTab, session string) templ.Component {
	return components.BotScreen(h.botHeader(ctx, id, tab), h.botPanel(ctx, id, tab, session))
}

// botPanel is the panel of one tab of a bot. The knowledge tab holds the sources, the memory and the skills.
func (h *Handlers) botPanel(ctx context.Context, id string, tab state.BotTab, session string) templ.Component {
	switch tab {
	case state.BotTabKnowledge:
		return components.BotKnowledge(h.KnowledgeSourcesPage(ctx, id), h.MemoryPage(ctx, id), h.SkillsPage(ctx, id))
	case state.BotTabAutomations:
		return h.SchedulesPage(ctx, id)
	case state.BotTabConnections:
		return h.MCPPage(ctx, id)
	case state.BotTabHistory:
		return h.ChangesPage(ctx, id)
	case state.BotTabSettings:
		// The settings tab is the bot form, open with the stored values; its network exceptions and deletion are under it.
		return components.BotDetail(h.withStoredEditor(ctx, id, h.botDetail(ctx, id, state.BotDetail{ID: id})))
	default:
		return h.ChatPage(ctx, id, session)
	}
}

// botHeader is the header of a bot. A bot that cannot be read has no name: its panel reports why.
func (h *Handlers) botHeader(ctx context.Context, id string, tab state.BotTab) state.BotHeader {
	header := state.BotHeader{ID: id, Active: tab}
	bot, err := h.uc.GetBot.Execute(ctx, id)
	if err != nil {
		return header
	}
	// The provider names only label the header; when the list cannot be read the model shows its raw provider id, and the
	// panel reports the failure.
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		providers = nil
	}
	view := botView(bot, providerNames(providers))
	header.Name = view.Name
	header.Paused = view.Paused
	header.ChatProvider = view.ChatProvider
	header.ChatModel = view.ChatModel
	return header
}

// botTabRoute answers the shell of a bot with the tab the path names; an unknown tab is not found.
func (h *Handlers) botTabRoute(w http.ResponseWriter, r *http.Request) {
	tab, ok := state.ParseBotTab(chi.URLParam(r, "tab"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	web.Render(w, r, http.StatusOK, h.BotTabPage(r.Context(), chi.URLParam(r, "id"), tab, r.URL.Query().Get("session")))
}
