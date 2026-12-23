package components_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/agent_settings/presentation/components"
)

func render(t *testing.T, component templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &buf))
	return buf.String()
}

func selectSlot(value string, options ...ui.SelectOption) components.BarSlot {
	return components.BarSlot{Select: ui.OptionSelectProps{
		Label: "Agente", Value: value, DefaultLabel: "gentle-shell", Options: options,
		Attrs: map[string]any{"hx-post": "/agent-settings/runtime"},
	}}
}

func TestPlaceholderLoadsTheBarOnPageLoad(t *testing.T) {
	body := render(t, components.AgentSettingsBarPlaceholder())

	require.Contains(t, body, `id="agent-settings-bar"`)
	require.Contains(t, body, `hx-get="/agent-settings/bar"`)
	require.Contains(t, body, `hx-trigger="load"`)
}

func TestBarRendersEverySelectorWithoutAFooter(t *testing.T) {
	props := components.AgentSettingsBarProps{
		Runtime:        selectSlot("pi", ui.SelectOption{Value: "pi", Label: "pi"}),
		Model:          selectSlot(""),
		Thinking:       selectSlot(""),
		Profile:        selectSlot(""),
		ShowProfile:    true,
		ActiveRuntime:  "pi",
		ActiveModel:    "gemini-3.8-flash",
		ActiveThinking: "Medium",
		ActiveProfile:  "Gemini (activo)",
		Tooltip:        "tip",
	}

	body := render(t, components.AgentSettingsBar(props))

	require.Equal(t, 4, strings.Count(body, "select-pill-input"))
	require.Contains(t, body, `title="tip"`)
	require.NotContains(t, body, "leading-none", "the bar has no footer note")
	require.Contains(t, body, `<option value="pi" selected>pi</option>`)
	require.Contains(t, body, "data-theme-cycle")
	require.Contains(t, body, "session-bar-root")
}

func TestBarHidesProfileSelectorWhenShowProfileIsFalse(t *testing.T) {
	props := components.AgentSettingsBarProps{
		Runtime:     selectSlot("agy", ui.SelectOption{Value: "agy", Label: "agy"}),
		Model:       selectSlot(""),
		Thinking:    selectSlot(""),
		Profile:     selectSlot(""),
		ShowProfile: false,
		StatusTitle: "Ajustes de sesión",
	}

	body := render(t, components.AgentSettingsBar(props))

	require.Equal(t, 3, strings.Count(body, "select-pill-input"), "profile select must be hidden")
	require.Contains(t, body, "Ajustes de sesión")
}

func TestBarShowsOnlyTheErrorWhenTheSettingsCannotBeRead(t *testing.T) {
	body := render(t, components.AgentSettingsBar(components.AgentSettingsBarProps{Error: "boom"}))

	require.Contains(t, body, "boom")
	require.NotContains(t, body, "select-pill-input")
}

func TestBarSlotErrorReplacesOnlyThatSelector(t *testing.T) {
	props := components.AgentSettingsBarProps{
		Runtime:     selectSlot(""),
		Model:       components.BarSlot{Err: "catálogo no disponible"},
		Thinking:    selectSlot(""),
		Profile:     selectSlot(""),
		ShowProfile: true,
	}

	body := render(t, components.AgentSettingsBar(props))

	require.Contains(t, body, "catálogo no disponible")
	require.Equal(t, 3, strings.Count(body, "select-pill-input"))
}

func TestBarResponseAppendsANoticeOutOfBandOnlyWhenThereIsOne(t *testing.T) {
	props := components.AgentSettingsBarProps{Runtime: selectSlot("")}

	without := render(t, components.BarResponse(props, "", "n-1"))
	with := render(t, components.BarResponse(props, "perfil no encontrado: Ghost", "n-2"))

	require.NotContains(t, without, "hx-swap-oob")
	require.Contains(t, with, `id="n-2"`)
	require.Contains(t, with, `hx-swap-oob="beforeend:#toasts"`)
	require.Contains(t, with, "perfil no encontrado: Ghost")
}

// The pending model slot refreshes the bar itself until the list arrives, and morphs it so the open lists survive.
func TestPendingModelsSlotPollsTheBarWithAMorphSwap(t *testing.T) {
	props := components.AgentSettingsBarProps{
		Runtime:     selectSlot("pi", ui.SelectOption{Value: "pi", Label: "pi"}),
		Model:       components.BarSlot{Loading: "Cargando modelos…"},
		Thinking:    selectSlot(""),
		Profile:     selectSlot(""),
		ShowProfile: true,
	}

	body := render(t, components.AgentSettingsBar(props))

	require.Contains(t, body, "Cargando modelos…")
	require.Contains(t, body, `hx-get="/agent-settings/bar"`)
	require.Contains(t, body, `hx-trigger="every 3s [!document.hidden]"`)
	require.Contains(t, body, `hx-swap="morph:outerHTML"`)
	require.Contains(t, body, `hx-sync="this:replace"`)
	require.Equal(t, 3, strings.Count(body, "select-pill-input"), "the model selector is replaced by the loading text")
}

// The refresh row posts the manual refresh and carries the notice of a failed refresh.
func TestBarRefreshRowPostsTheManualRefreshAndShowsTheNotice(t *testing.T) {
	props := components.AgentSettingsBarProps{
		Runtime:       selectSlot(""),
		Model:         selectSlot(""),
		Thinking:      selectSlot(""),
		Profile:       selectSlot(""),
		ModelsRefresh: true,
		RefreshLabel:  "Actualizar modelos",
		ModelsNotice:  "La última actualización de modelos falló: boom",
	}

	body := render(t, components.AgentSettingsBar(props))

	require.Contains(t, body, `hx-post="/agent-settings/models/refresh"`)
	require.Contains(t, body, "Actualizar modelos")
	require.Contains(t, body, "La última actualización de modelos falló: boom")
}

func TestLimitsCardDisablesBothCapsWhileTheSwitchIsOff(t *testing.T) {
	props := components.ResourceLimitsProps{
		Loaded: true, MemoryMB: "2048", CPUPercent: "", Enabled: false,
		Title: "Límites de recursos", Switch: "Limitar", NoLimitText: "sin límite", Help: "h",
	}

	body := render(t, components.ResourceLimitsCard(props))

	require.Contains(t, body, `id="agent-settings-limits"`)
	require.Equal(t, 2, strings.Count(body, `disabled`))
	require.NotContains(t, body, "checked")
	require.Contains(t, body, `placeholder="sin límite"`)
	require.Contains(t, body, `hx-post="/agent-settings/limits/memory"`)
	require.Contains(t, body, `hx-post="/agent-settings/limits/cpu"`)
	require.Contains(t, body, `hx-post="/agent-settings/limits/enabled"`)
}

func TestLimitsCardEnablesTheCapsWhenTheSwitchIsOn(t *testing.T) {
	body := render(t, components.ResourceLimitsCard(components.ResourceLimitsProps{Loaded: true, Enabled: true}))

	require.NotContains(t, body, "disabled")
	require.Contains(t, body, "checked")
}

func TestLimitsCardShowsTheNoticeAboveTheValues(t *testing.T) {
	props := components.ResourceLimitsProps{Loaded: true, Enabled: true, MemoryMB: "256", Notice: "error de persistencia"}

	body := render(t, components.ResourceLimitsCard(props))

	require.Contains(t, body, "error de persistencia")
	require.Contains(t, body, `value="256"`)
}

func TestLimitsCardShowsOnlyTheErrorWhenItDidNotLoad(t *testing.T) {
	body := render(t, components.ResourceLimitsCard(components.ResourceLimitsProps{Title: "T", Error: "no leído"}))

	require.Contains(t, body, "no leído")
	require.NotContains(t, body, "select-pill-input")
	require.NotContains(t, body, `type="checkbox"`)
}
