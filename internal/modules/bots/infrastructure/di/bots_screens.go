package di

import (
	"context"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Routes mounts the htmx endpoints of the bots screens. They sit under the same access and cross-site guards as the rest
// of the app, because the composition root mounts them on its router.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
	if m.folderPicker != nil {
		m.folderPicker.Mount(r)
	}
	m.mountKnowledgePicker(r)
}

// botTabIcon is the glyph of the bots tabs.
const botTabIcon = "✦"

// Tabs returns the dock routes of the bots screens. The parent registers them in the dock registry.
func (m *Module) Tabs() []dock.Route {
	return []dock.Route{
		{
			Name:    "bots-providers",
			Pattern: state.ProvidersPath,
			Icon:    "◎",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.ProvidersTabTitle(ctx)
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return m.handlers.ProvidersPage(ctx)
			},
		},
		{
			Name:    "bots-permissions",
			Pattern: state.PermissionsPath,
			Icon:    "⚑",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.PermissionsTabTitle(ctx)
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return m.handlers.PermissionsPage(ctx)
			},
		},
		{
			Name:    "bots-web",
			Pattern: state.WebPath,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.WebSearchTabTitle(ctx)
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return m.handlers.WebPage(ctx)
			},
		},
		{
			Name:    "bots",
			Pattern: state.BotsPath,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.BotsTabTitle(ctx)
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return m.handlers.BotsPage(ctx)
			},
		},
		{
			Name:    "bot",
			Pattern: state.BotPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.BotTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotPage(ctx, params["id"])
			},
		},
		{
			Name:    "bot-memory",
			Pattern: state.BotMemoryPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.MemoryTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabKnowledge, "")
			},
		},
		{
			Name:    "bot-skills",
			Pattern: state.BotSkillsPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.SkillsTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabKnowledge, "")
			},
		},
		{
			Name:    "bot-mcp",
			Pattern: state.BotMCPPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.MCPTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabConnections, "")
			},
		},
		{
			Name:    "bot-schedules",
			Pattern: state.BotSchedulesPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.SchedulesTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabAutomations, "")
			},
		},
		{
			Name:    "bot-chat",
			Pattern: state.BotChatPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.ChatTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabChat, "")
			},
		},
		{
			Name:    "bot-chat-session",
			Pattern: state.BotChatSessionPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.ChatTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabChat, params["session"])
			},
		},
		{
			Name:    "bot-changes",
			Pattern: state.BotChangesPattern,
			Icon:    botTabIcon,
			Title: func(ctx context.Context, params dock.Params) string {
				return m.handlers.ChangesTabTitle(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.BotTabPage(ctx, params["id"], state.BotTabHistory, "")
			},
		},
	}
}
