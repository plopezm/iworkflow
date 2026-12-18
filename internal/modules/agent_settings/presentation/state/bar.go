package state

import (
	"context"
	"fmt"

	"github.com/a-h/templ"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound/dto"
	presentation "iworkflow/internal/modules/agent_settings/presentation/components"
)

// Endpoints each selector posts its new value to. They are the inbound routes of the module.
const (
	runtimeEndpoint  = "/agent-settings/runtime"
	modelEndpoint    = "/agent-settings/model"
	profileEndpoint  = "/agent-settings/profile"
	thinkingEndpoint = "/agent-settings/thinking"
)

// BarData is what the bar handler read. A failed read keeps its message in the matching *Err field,
// and only that part of the bar shows the error.
//
// ModelsPending is set while the first listing of the agent is still running. ModelsLastError is the
// message of the last refresh that failed while a list is stored: the list is shown with a notice.
// ModelsRefresh tells whether the bar offers the manual refresh.
type BarData struct {
	Settings        dto.AgentSettingsDTO
	Runtimes        []string // installed runtimes, in selector order
	SettingsErr     string
	Models          []dto.ModelOptionDTO
	ModelsErr       string
	ModelsPending   bool
	ModelsLastError string
	ModelsRefresh   bool
	Levels          []string
	LevelsErr       string
	Profiles        dto.ProfileCatalogDTO
	ProfilesErr     string
}

// Bar builds the props of the agent settings bar. A failed read of the stored settings replaces the
// whole bar; a failed list replaces only its own selector.
func Bar(ctx context.Context, data BarData) presentation.AgentSettingsBarProps {
	if data.SettingsErr != "" {
		return presentation.AgentSettingsBarProps{Error: data.SettingsErr, Tooltip: msgAppliesToNewTasksHint.T(ctx)}
	}
	showProfile := dto.RuntimeSupportsProfiles(data.Settings.Runtime) && len(data.Profiles.Names) > 0 && data.ProfilesErr == ""
	// The refresh row is hidden while the first listing runs: the bar polls itself then.
	refreshRow := data.ModelsRefresh && !data.ModelsPending
	return presentation.AgentSettingsBarProps{
		Tooltip:        msgAppliesToNewTasksHint.T(ctx),
		StatusTitle:    msgSessionSettings.T(ctx),
		Runtime:        runtimeSlot(ctx, data),
		Model:          modelSlot(ctx, data),
		Thinking:       thinkingSlot(ctx, data),
		Profile:        profileSlot(ctx, data),
		ShowProfile:    showProfile,
		ActiveRuntime:  activeRuntimeName(data.Settings),
		ActiveModel:    activeModelName(ctx, data),
		ActiveThinking: activeThinkingName(ctx, data.Settings),
		ActiveProfile:  activeProfileName(ctx, data),
		ModelsRefresh:  refreshRow,
		ModelsNotice:   modelsNotice(ctx, data),
		RefreshLabel:   msgRefreshModels.T(ctx),
	}
}

// modelsNotice is the discreet line for a failed refresh. It is only shown when a list is stored and offered: a
// runtime with only a failure shows that failure in its selector instead.
func modelsNotice(ctx context.Context, data BarData) string {
	if data.ModelsPending || data.ModelsErr != "" || data.ModelsLastError == "" {
		return ""
	}
	return msgModelsRefreshFailed.Fmt(ctx, map[string]string{"error": data.ModelsLastError})
}

// runtimeSlot lists the installed agents. While no agent is chosen, the empty choice reads "Choose an agent": it is not
// an agent, so nothing is preselected.
func runtimeSlot(ctx context.Context, data BarData) presentation.BarSlot {
	settings := data.Settings
	options := make([]components.SelectOption, 0, len(data.Runtimes))
	for _, id := range data.Runtimes {
		options = append(options, components.SelectOption{Value: id, Label: id})
	}
	return presentation.BarSlot{Select: components.OptionSelectProps{
		Label:        msgAgent.T(ctx),
		Value:        stringOrEmpty(settings.Runtime),
		DefaultLabel: msgChooseAgent.T(ctx),
		Options:      options,
		Icon:         IconRuntime,
		Class:        "select-pill-compact flex-1 min-w-0",
		Attrs:        changeAttrs(runtimeEndpoint),
	}}
}

func modelSlot(ctx context.Context, data BarData) presentation.BarSlot {
	options := make([]components.SelectOption, 0, len(data.Models))
	for _, model := range data.Models {
		options = append(options, components.SelectOption{
			Value: dto.EncodeModelValue(model.Provider, model.Model),
			Label: model.Model,
			Group: model.Provider,
		})
	}
	loading := ""
	if data.ModelsPending {
		loading = msgLoadingModels.T(ctx)
	}
	return presentation.BarSlot{
		Err:     data.ModelsErr,
		Loading: loading,
		Select: components.OptionSelectProps{
			Label:        msgModel.T(ctx),
			Value:        currentModelValue(data.Settings),
			DefaultLabel: msgDefault.T(ctx),
			Options:      options,
			Icon:         IconModel,
			Class:        "select-pill-compact flex-[1.3] min-w-0",
			Attrs:        changeAttrs(modelEndpoint),
		},
	}
}

func thinkingSlot(ctx context.Context, data BarData) presentation.BarSlot {
	options := make([]components.SelectOption, 0, len(data.Levels))
	for _, id := range data.Levels {
		options = append(options, components.SelectOption{Value: id, Label: thinkingLabel(ctx, id)})
	}
	return presentation.BarSlot{
		Err: data.LevelsErr,
		Select: components.OptionSelectProps{
			Label:        msgThinking.T(ctx),
			Value:        stringOrEmpty(data.Settings.Thinking),
			DefaultLabel: msgDefault.T(ctx),
			Options:      options,
			Icon:         IconThinking,
			Class:        "select-pill-compact flex-[0.9] min-w-0",
			Attrs:        changeAttrs(thinkingEndpoint),
		},
	}
}

func profileSlot(ctx context.Context, data BarData) presentation.BarSlot {
	options := make([]components.SelectOption, 0, len(data.Profiles.Names))
	for _, name := range data.Profiles.Names {
		options = append(options, components.SelectOption{
			Value: name,
			Label: profileLabel(ctx, name, data.Profiles.Active),
		})
	}
	defaultLabel := msgDefault.T(ctx)
	if data.Profiles.Active != nil && *data.Profiles.Active != "" {
		defaultLabel = fmt.Sprintf("%s (%s)", msgDefault.T(ctx), *data.Profiles.Active)
	}
	return presentation.BarSlot{
		Err: data.ProfilesErr,
		Select: components.OptionSelectProps{
			Label:        msgProfile.T(ctx),
			Value:        stringOrEmpty(data.Settings.Profile),
			DefaultLabel: defaultLabel,
			Options:      options,
			Icon:         IconProfile,
			Class:        "select-pill-profile min-w-0 flex-1",
			Attrs:        changeAttrs(profileEndpoint),
		},
	}
}

// thinkingLabel is the translated text of a reasoning level; unknown identifiers show as they are.
func thinkingLabel(ctx context.Context, id string) string {
	labels := map[string]i18n.Msg{
		"off":     msgThinkingOff,
		"minimal": msgThinkingMinimal,
		"low":     msgThinkingLow,
		"medium":  msgThinkingMedium,
		"high":    msgThinkingHigh,
		"xhigh":   msgThinkingXHigh,
		"max":     msgThinkingMax,
	}
	if label, known := labels[id]; known {
		return label.T(ctx)
	}
	return id
}

// profileLabel marks the profile that is active in the global catalog.
func profileLabel(ctx context.Context, name string, active *string) string {
	if active != nil && *active == name {
		return msgActiveSuffix.Fmt(ctx, map[string]string{"name": name})
	}
	return name
}

// currentModelValue is the encoded value of the saved model, or "" when none is saved.
func currentModelValue(settings dto.AgentSettingsDTO) string {
	if settings.ModelProvider == nil || settings.ModelID == nil {
		return ""
	}
	return dto.EncodeModelValue(*settings.ModelProvider, *settings.ModelID)
}

// activeRuntimeName is the agent in use, or "" while none is chosen.
func activeRuntimeName(settings dto.AgentSettingsDTO) string {
	return stringOrEmpty(settings.Runtime)
}

func activeModelName(ctx context.Context, data BarData) string {
	if data.Settings.ModelID != nil && *data.Settings.ModelID != "" {
		return *data.Settings.ModelID
	}
	return msgDefault.T(ctx)
}

func activeThinkingName(ctx context.Context, settings dto.AgentSettingsDTO) string {
	if settings.Thinking != nil && *settings.Thinking != "" {
		return thinkingLabel(ctx, *settings.Thinking)
	}
	return msgDefault.T(ctx)
}

func activeProfileName(ctx context.Context, data BarData) string {
	if data.Settings.Profile != nil && *data.Settings.Profile != "" {
		name := *data.Settings.Profile
		return profileLabel(ctx, name, data.Profiles.Active)
	}
	if data.Profiles.Active != nil && *data.Profiles.Active != "" {
		return profileLabel(ctx, *data.Profiles.Active, data.Profiles.Active)
	}
	return msgDefault.T(ctx)
}

// changeAttrs makes a selector post its value (form field "value") to endpoint on every change,
// and swap the whole bar with the response. The selector is disabled while its request runs.
func changeAttrs(endpoint string) templ.Attributes {
	return templ.Attributes{
		"name":            "value",
		"hx-post":         endpoint,
		"hx-trigger":      "change",
		"hx-target":       "#" + presentation.BarID,
		"hx-swap":         "morph:outerHTML",
		"hx-indicator":    "#" + presentation.BarID,
		"hx-disabled-elt": "#" + presentation.BarID + " select",
	}
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// cardChangeAttrs makes the selector of the agent card post its value and replace the card with the answer.
func cardChangeAttrs() templ.Attributes {
	return templ.Attributes{
		"name":            "value",
		"hx-post":         presentation.RuntimeCardPath,
		"hx-trigger":      "change",
		"hx-target":       "#" + presentation.RuntimeCardID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}
