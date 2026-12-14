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
	"iworkflow/internal/modules/agent_settings/presentation/components"
)

// renderAgentPromptIn renders a component with the request language set to locale. The result is unescaped, so the
// assertions compare the visible text and the attribute values as the browser reads them.
func renderAgentPromptIn(t *testing.T, locale i18n.Locale, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))
	return html.UnescapeString(buf.String())
}

// The first-run agent prompt names itself in the language of the request, for every supported language.
func TestAgentPromptRendersItsTitleInEveryLanguage(t *testing.T) {
	titles := map[i18n.Locale]string{
		i18n.En: "Which agent do you want to use?",
		i18n.Es: "¿Qué agente quieres usar?",
		i18n.Zh: "你想使用哪个代理？",
		i18n.De: "Welchen Agenten möchtest du nutzen?",
		i18n.Fr: "Quel agent voulez-vous utiliser ?",
	}
	for _, locale := range i18n.All {
		t.Run(locale.Code(), func(t *testing.T) {
			body := renderAgentPromptIn(t, locale, components.AgentPrompt([]string{"pi"}, ""))

			require.Contains(t, body, titles[locale])
			require.Contains(t, body, `role="dialog"`)
			require.Contains(t, body, `aria-modal="true"`)
		})
	}
}

func TestAgentPromptHasOneButtonPerInstalledAgentThatPostsItsChoice(t *testing.T) {
	body := renderAgentPromptIn(t, i18n.En, components.AgentPrompt([]string{"gentle-shell", "pi"}, ""))

	require.Equal(t, 2, strings.Count(body, `<button type="button"`))
	require.Contains(t, body, `>gentle-shell</button>`)
	require.Contains(t, body, `>pi</button>`)
	require.Contains(t, body, `hx-post="/agent-settings/prompt"`)
	require.Contains(t, body, `{"runtime":"gentle-shell"}`)
	require.Contains(t, body, `{"runtime":"pi"}`)
	require.Contains(t, body, `hx-target="#agent-prompt"`)
	require.Contains(t, body, `hx-swap="outerHTML"`)
}

func TestAgentPromptShowsTheRefusalInsideTheDialog(t *testing.T) {
	body := renderAgentPromptIn(t, i18n.Es, components.AgentPrompt([]string{"pi"}, "agente no instalado: claude"))

	require.Contains(t, body, "agente no instalado: claude")
	require.Contains(t, body, `id="agent-prompt"`, "the dialog is the one that stays open")
}

func TestAgentPromptPlaceholderLoadsThePromptOnceAndSwapsItself(t *testing.T) {
	body := renderAgentPromptIn(t, i18n.Es, components.AgentPromptPlaceholder())

	require.Contains(t, body, `id="agent-prompt-slot"`)
	require.Contains(t, body, `hx-get="/agent-settings/prompt"`)
	require.Contains(t, body, `hx-trigger="load"`)
	require.Contains(t, body, `hx-swap="outerHTML"`)
}

// The mode prompt listens for this exact event name.
func TestAgentPromptChosenEventIsTheNameTheModePromptListensFor(t *testing.T) {
	require.Equal(t, "agent-chosen", components.AgentPromptChosenEvent)
}
