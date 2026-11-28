package components_test

import (
	"bytes"
	"context"
	"html"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/preferences/presentation/components"
)

// renderInLocale renders a component with the request language set to locale.
func renderInLocale(t *testing.T, locale i18n.Locale, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))
	return html.UnescapeString(buf.String())
}

// The first-run prompt names itself in the language of the request, for every supported language.
func TestAgentModePromptRendersItsTitleInEveryLanguage(t *testing.T) {
	titles := map[i18n.Locale]string{
		i18n.En: "How do you want to use agents?",
		i18n.Es: "¿Cómo quieres usar los agentes?",
		i18n.Zh: "你想如何使用代理？",
		i18n.De: "Wie möchtest du Agenten nutzen?",
		i18n.Fr: "Comment voulez-vous utiliser les agents ?",
	}
	for _, locale := range i18n.All {
		t.Run(locale.Code(), func(t *testing.T) {
			body := renderInLocale(t, locale, components.AgentModePrompt(""))

			require.Contains(t, body, titles[locale])
			require.Contains(t, body, `role="dialog"`)
			require.Contains(t, body, `aria-modal="true"`)
			require.Contains(t, body, `sm:grid-cols-2`)
			require.Contains(t, body, `max-h-[90dvh]`)
		})
	}
}

func TestAgentModePromptChoicesAreOneButtonPerModeWithItsPicture(t *testing.T) {
	body := renderInLocale(t, i18n.En, components.AgentModePrompt(""))

	require.Equal(t, 2, strings.Count(body, `<button type="button"`))
	require.Equal(t, 2, strings.Count(body, `<svg`))
	require.Equal(t, 2, strings.Count(body, `aria-hidden="true"`))
	require.Contains(t, body, `{"mode":"chat"}`)
}

func TestAgentModePromptShowsTheErrorInsideTheDialog(t *testing.T) {
	body := renderInLocale(t, i18n.Es, components.AgentModePrompt(`modo de agente no válido: "tui"`))

	require.Contains(t, body, `modo de agente no válido: "tui"`)
}

func TestAgentModePromptPlaceholderLoadsThePromptOnce(t *testing.T) {
	body := renderInLocale(t, i18n.Es, components.AgentModePromptPlaceholder())

	require.Contains(t, body, `hx-get="/preferences/agent-mode/prompt"`)
	require.Contains(t, body, `hx-trigger="load"`)
	require.Contains(t, body, `hx-swap="outerHTML"`)
}
