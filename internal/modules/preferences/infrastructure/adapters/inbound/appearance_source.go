package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/application"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/presentation/state"
)

// AppearanceSource puts the saved look in the request context. The document reads it while it renders, so the
// stored values are in the first paint; requests that render no document never touch the database. The read is
// built once here and runs at most once per request, when the first page asks for the look.
func AppearanceSource(logger *slog.Logger, getAppearance *application.GetAppearance) func(http.Handler) http.Handler {
	read := func(ctx context.Context) components.AppearanceState {
		look, err := getAppearance.Execute(ctx)
		if err != nil {
			// A failed or corrupt read shows the defaults, explicitly; the log keeps the cause.
			look = models.DefaultAppearance()
			if errors.Is(err, domainerrors.ErrCorruptAppearance) {
				logger.Warn("the saved appearance is corrupt, using the defaults", "error", err)
			} else {
				logger.Warn("could not read the saved appearance, using the defaults", "error", err)
			}
		}
		return state.NewAppearanceState(look)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(web.WithAppearance(r.Context(), read)))
		})
	}
}
