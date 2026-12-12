package inbound

import (
	"context"
	"log/slog"
	"net/http"

	corecomponents "iworkflow/internal/core/components"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/application"
	"iworkflow/internal/modules/preferences/presentation/state"
)

// AppearanceSource puts the saved look in the request context. The document reads it while it renders, so the
// stored values are in the first paint; requests that render no document never touch the database.
func AppearanceSource(logger *slog.Logger, getAppearance *application.GetAppearance) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			source := func(ctx context.Context) corecomponents.Appearance {
				look, err := getAppearance.Execute(ctx)
				if err != nil {
					logger.Warn("could not read the saved appearance, using the defaults", "error", err)
				}
				return state.NewAppearanceValues(look)
			}
			next.ServeHTTP(w, r.WithContext(web.WithAppearance(r.Context(), source)))
		})
	}
}
