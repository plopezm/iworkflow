package state_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/agent_settings/presentation/components"
	"iworkflow/internal/modules/agent_settings/presentation/state"
)

func inLocale(locale i18n.Locale) context.Context {
	return i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
}

func str(value string) *string { return &value }

func healthyData() state.BarData {
	return state.BarData{
		Settings: dto.AgentSettingsDTO{Runtime: str("pi"), ModelProvider: str("anthropic"), ModelID: str("claude-5"),
			Thinking: str("xhigh"), Profile: str("Gentleman")},
		Runtimes: []string{"gentle-shell", "pi", "claude", "cursor"},
		Models:   []dto.ModelOptionDTO{{Provider: "anthropic", Model: "claude-5"}, {Provider: "openai", Model: "gpt-5"}},
		Levels:   []string{"off", "xhigh", "unknown-level"},
		Profiles: dto.ProfileCatalogDTO{Active: str("Claude"), Names: []string{"Claude", "Gentleman"}},
	}
}

// There is no default agent: every installed agent is an option, gentle-shell included, and nothing is preselected.
func TestBarOffersEveryInstalledAgentAndSelectsTheSavedOne(t *testing.T) {
	props := state.Bar(context.Background(), healthyData())

	require.Equal(t, "Choose an agent", props.Runtime.Select.DefaultLabel)
	require.Equal(t, "pi", props.Runtime.Select.Value)
	values := make([]string, 0)
	for _, option := range props.Runtime.Select.Options {
		values = append(values, option.Value)
	}
	require.Equal(t, []string{"gentle-shell", "pi", "claude", "cursor"}, values, "the installed agents are the choices")
}

// With no agent chosen the selector shows the placeholder in the language of the page, the profile selector stays hidden
// and no agent is named as active.
func TestBarWithNoAgentChosenShowsThePlaceholderAndNoProfile(t *testing.T) {
	data := healthyData()
	data.Settings.Runtime = nil

	english := state.Bar(context.Background(), data)
	spanish := state.Bar(inLocale(i18n.Es), data)

	require.Empty(t, english.Runtime.Select.Value, "nothing is preselected")
	require.Equal(t, "Choose an agent", english.Runtime.Select.DefaultLabel)
	require.Equal(t, "Elige un agente", spanish.Runtime.Select.DefaultLabel)
	require.False(t, english.ShowProfile)
	require.Empty(t, english.ActiveRuntime)
}

func TestBarEncodesModelOptionsAndGroupsThemByProvider(t *testing.T) {
	props := state.Bar(context.Background(), healthyData())

	options := props.Model.Select.Options
	require.Len(t, options, 2)
	require.Equal(t, dto.EncodeModelValue("anthropic", "claude-5"), options[0].Value)
	require.Equal(t, "anthropic", options[0].Group)
	require.Equal(t, "claude-5", options[0].Label)
	require.Equal(t, dto.EncodeModelValue("anthropic", "claude-5"), props.Model.Select.Value)
}

func TestBarMarksTheActiveProfileAndTranslatesReasoningLevels(t *testing.T) {
	props := state.Bar(inLocale(i18n.Es), healthyData())

	require.Equal(t, "Claude (activo)", props.Profile.Select.Options[0].Label)
	require.Equal(t, "Gentleman", props.Profile.Select.Options[1].Label)
	require.Equal(t, "No reasoning", props.Thinking.Select.Options[0].Label, "the Rust text is kept as is")
	require.Equal(t, "Very high", props.Thinking.Select.Options[1].Label)
	require.Equal(t, "unknown-level", props.Thinking.Select.Options[2].Label, "unknown ids show as they are")
}

func TestBarSettingsErrorReplacesTheWholeBar(t *testing.T) {
	data := state.BarData{SettingsErr: "perfil no encontrado: x"}

	props := state.Bar(context.Background(), data)

	require.Equal(t, "perfil no encontrado: x", props.Error)
	require.Empty(t, props.Runtime.Select.Options)
	require.NotEmpty(t, props.Tooltip, "the tooltip is still translated")
}

func TestBarListErrorReplacesOnlyItsSelector(t *testing.T) {
	data := healthyData()
	data.ModelsErr = "tiempo de espera agotado listando modelos"
	data.Models = nil

	props := state.Bar(context.Background(), data)

	require.Equal(t, "tiempo de espera agotado listando modelos", props.Model.Err)
	require.Empty(t, props.Runtime.Err)
	require.Empty(t, props.Thinking.Err)
	require.Empty(t, props.Profile.Err)
}

// While the first listing is pending the model slot shows the loading text instead of the selector, and the bar offers
// no refresh row: the bar polls itself until the list arrives.
func TestBarPendingModelsShowALoadingSlotAndNoRefreshRow(t *testing.T) {
	data := healthyData()
	data.Models = nil
	data.ModelsPending = true
	data.ModelsRefresh = true

	english := state.Bar(context.Background(), data)
	spanish := state.Bar(inLocale(i18n.Es), data)

	require.Equal(t, "Loading models…", english.Model.Loading)
	require.Equal(t, "Cargando modelos…", spanish.Model.Loading)
	require.Empty(t, english.Model.Err, "pending is not an error")
	require.False(t, english.ModelsRefresh, "the poll refreshes the bar, the button is not needed yet")
}

// A list kept after a failed refresh stays selectable; the failure is a notice under the bar, in the language of the page.
func TestBarNoticesAFailedRefreshWhileKeepingTheStoredList(t *testing.T) {
	data := healthyData()
	data.ModelsRefresh = true
	data.ModelsLastError = "tiempo de espera agotado listando modelos"

	props := state.Bar(inLocale(i18n.En), data)

	require.Empty(t, props.Model.Loading)
	require.Len(t, props.Model.Select.Options, 2, "the stored list is kept")
	require.Equal(t, "Last model refresh failed: tiempo de espera agotado listando modelos", props.ModelsNotice)
	require.True(t, props.ModelsRefresh)
	require.Equal(t, "Refresh models", props.RefreshLabel)
}

// A runtime with only a failure shows the failure in its selector and keeps the refresh row, which is the retry.
func TestBarFailureOnlyShowsTheErrorAndTheRetryRow(t *testing.T) {
	data := healthyData()
	data.Models = nil
	data.ModelsErr = "error de catálogo: tiempo de espera agotado"
	data.ModelsRefresh = true

	props := state.Bar(context.Background(), data)

	require.Equal(t, "error de catálogo: tiempo de espera agotado", props.Model.Err)
	require.True(t, props.ModelsRefresh)
	require.Empty(t, props.ModelsNotice, "the error already says it")
}

func TestBarChangeAttributesPostTheValueAndSwapTheWholeBar(t *testing.T) {
	props := state.Bar(context.Background(), healthyData())

	attrs := props.Runtime.Select.Attrs
	require.Equal(t, "/agent-settings/runtime", attrs["hx-post"])
	require.Equal(t, "value", attrs["name"])
	require.Equal(t, "change", attrs["hx-trigger"])
	require.Equal(t, "#agent-settings-bar", attrs["hx-target"])
	require.Equal(t, "morph:outerHTML", attrs["hx-swap"], "morphing keeps the focus and the open list")
	require.Equal(t, "#agent-settings-bar", attrs["hx-indicator"], "the bar shows it is loading")
	require.Equal(t, "#agent-settings-bar select", attrs["hx-disabled-elt"])
	require.Equal(t, "/agent-settings/profile", props.Profile.Select.Attrs["hx-post"])
}

// The tooltip is the text that every language must carry; it is checked here so a missing
// translation shows up as an empty string.
func TestBarTooltipIsTranslatedInEveryLanguage(t *testing.T) {
	for _, locale := range []i18n.Locale{i18n.En, i18n.Es, i18n.Zh, i18n.De, i18n.Fr} {
		props := state.Bar(inLocale(locale), healthyData())
		require.NotEmpty(t, props.Tooltip, string(locale))
	}
}

func TestBarReturnsTheTooltipForTheErrorCaseToo(t *testing.T) {
	props := state.Bar(inLocale(i18n.Fr), state.BarData{SettingsErr: "x"})

	require.NotEmpty(t, props.Tooltip)
	require.Equal(t, components.AgentSettingsBarProps{Error: "x", Tooltip: props.Tooltip}, props)
}

func TestLimitsTranslateAndReportEmptyCapsAsNoLimit(t *testing.T) {
	ctx := inLocale(i18n.De)

	props := state.Limits(ctx, state.LimitsData{Settings: dto.AgentSettingsDTO{MemoryLimitMB: nil}})

	require.True(t, props.Loaded)
	require.Equal(t, "", props.MemoryMB)
	require.Equal(t, "kein Limit", props.NoLimitText)
	require.Equal(t, "Ressourcenlimits", props.Title)
	require.True(t, props.Enabled)
}

func TestLimitsReadErrorIsNotLoaded(t *testing.T) {
	props := state.Limits(context.Background(), state.LimitsData{Err: "locked"})

	require.False(t, props.Loaded)
	require.Equal(t, "locked", props.Error)
	require.NotEmpty(t, props.Title)
}

func TestLimitsCarryTheNoticeAndTheSwitch(t *testing.T) {
	props := state.Limits(context.Background(), state.LimitsData{
		Settings: dto.AgentSettingsDTO{LimitsDisabled: true, CPULimitPercent: func() *uint32 { v := uint32(40); return &v }()},
		Notice:   "error de persistencia",
	})

	require.False(t, props.Enabled)
	require.Equal(t, "40", props.CPUPercent)
	require.Equal(t, "error de persistencia", props.Notice)
}

func TestBarPopulatesActiveSessionSummary(t *testing.T) {
	ctx := inLocale(i18n.Es)

	// Con datos explícitos guardados:
	props := state.Bar(ctx, healthyData())
	require.Equal(t, "pi", props.ActiveRuntime)
	require.Equal(t, "claude-5", props.ActiveModel)
	require.Equal(t, "Very high", props.ActiveThinking)
	require.Equal(t, "Gentleman", props.ActiveProfile)
	require.Equal(t, "Ajustes de sesión", props.StatusTitle)

	// Con settings por defecto (sin runtime, modelo ni perfil explícito):
	dataDefault := state.BarData{
		Settings: dto.AgentSettingsDTO{},
		Profiles: dto.ProfileCatalogDTO{Active: str("Gemini"), Names: []string{"Claude", "Gemini"}},
	}
	propsDefault := state.Bar(ctx, dataDefault)
	require.Empty(t, propsDefault.ActiveRuntime, "no agent chosen: none is named")
	require.Equal(t, "Por defecto", propsDefault.ActiveModel)
	require.Equal(t, "Por defecto", propsDefault.ActiveThinking)
	require.Equal(t, "Gemini (activo)", propsDefault.ActiveProfile, "toma el perfil activo global cuando no hay perfil fijado")
	require.Equal(t, "Por defecto (Gemini)", propsDefault.Profile.Select.DefaultLabel)
}

func TestBarShowProfile(t *testing.T) {
	ctx := context.Background()

	// 1. Runtime con soporte (pi) y perfiles disponibles -> true
	props := state.Bar(ctx, healthyData())
	require.True(t, props.ShowProfile)

	// 2. No agent chosen -> false: there is no default agent whose profiles would be offered
	defaultData := healthyData()
	defaultData.Settings.Runtime = nil
	require.False(t, state.Bar(ctx, defaultData).ShowProfile)

	// 3. Runtime sin soporte (claude, cursor, agy) -> false
	for _, rt := range []string{"claude", "cursor", "agy"} {
		rtData := healthyData()
		rtData.Settings.Runtime = str(rt)
		require.False(t, state.Bar(ctx, rtData).ShowProfile, "runtime %s should not show profile", rt)
	}

	// 4. Runtime con soporte pero catálogo de perfiles vacío -> false
	emptyProfilesData := healthyData()
	emptyProfilesData.Profiles.Names = []string{}
	require.False(t, state.Bar(ctx, emptyProfilesData).ShowProfile)

	// 5. Runtime con soporte pero error al leer perfiles -> false
	errProfilesData := healthyData()
	errProfilesData.ProfilesErr = "no gentle-pi"
	require.False(t, state.Bar(ctx, errProfilesData).ShowProfile)
}
