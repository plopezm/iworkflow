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
}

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
	}
}
