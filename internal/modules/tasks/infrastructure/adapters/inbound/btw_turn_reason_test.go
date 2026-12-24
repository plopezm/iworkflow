package inbound

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
)

// The reasons the use case gives a stopped or an interrupted answer are shown translated, like the other reasons of a
// failed turn. Each language has its own text, never the English one.
func TestBtwTurnErrorTranslatesTheStoppedAndInterruptedReasons(t *testing.T) {
	t.Parallel()
	cases := map[string]map[i18n.Locale]string{
		"the answer was stopped": {
			i18n.En: "The answer was stopped.",
			i18n.Es: "La respuesta se detuvo.",
			i18n.Zh: "回答已停止。",
			i18n.De: "Die Antwort wurde angehalten.",
			i18n.Fr: "La réponse a été arrêtée.",
		},
		"the answer was interrupted by a restart": {
			i18n.En: "The answer was interrupted by a restart.",
			i18n.Es: "La respuesta se interrumpió al reiniciar la aplicación.",
			i18n.Zh: "回答因应用重启而中断。",
			i18n.De: "Die Antwort wurde durch einen Neustart unterbrochen.",
			i18n.Fr: "La réponse a été interrompue par un redémarrage.",
		},
	}
	for raw, byLocale := range cases {
		for locale, want := range byLocale {
			ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
			assert.Equal(t, want, btwTurnError(ctx, raw), "%s in %s", raw, locale)
		}
	}
}
