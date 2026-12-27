// Package inbound holds the HTTP adapters of the agent settings module: htmx fragments for the
// agent bar and the limits card, the JSON API that replaces the Rust server functions, and the dock
// pages of the settings screen. Handlers decode input, call the use cases and render; they hold no
// business logic.
package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/agent_settings/presentation/components"
	"iworkflow/internal/modules/agent_settings/presentation/pages"
	"iworkflow/internal/modules/agent_settings/presentation/state"
)

// Handlers serves the module. It depends on the use cases only.
type Handlers struct {
	getSettings  *application.GetAgentSettings
	update       *application.UpdateAgentSettings
	listModels   *application.ListModels
	listProfiles *application.ListProfiles
	listRuntimes *application.ListRuntimes
	// notifier tells the other open pages that a change was saved; nil when nobody listens.
	notifier outbound.ChangeNotifierPort
	// changeMu serializes the read-modify-write of applyChange. Each save writes the whole settings
	// row, so two overlapping changes (two selectors) would otherwise both start from the same row and
	// the later save would drop the earlier change.
	changeMu sync.Mutex
	// logger reports the reads of the first-run agent prompt that fail; isAgentChosen and chooseAgent answer it. They
	// are nil until WithAgentPrompt is called, and then the prompt routes are not mounted.
	logger        *slog.Logger
	isAgentChosen *application.IsAgentChosen
	chooseAgent   *application.ChooseAgent
	// rescan probes the installed agents again for the agent card; nil leaves the card with the cached answers.
	rescan *application.RescanRuntimes
	// catalogStatus reads the stored state of the model list; refreshModels lists the models of the selected agent again.
	// Either is nil until WithModelCatalog is called: the bar then shows no notice and no refresh row.
	catalogStatus *application.GetModelCatalogStatus
	refreshModels *application.RefreshModelCatalog
	// sessions reads and drives the CLI sign-in of the runtimes with a subscription, shown in the agent card; nil leaves the
	// card without the sign-in control.
	sessions *application.SubscriptionSessions
}

// NewHandlers builds the handlers over the use cases of the module.
func NewHandlers(
	getSettings *application.GetAgentSettings,
	update *application.UpdateAgentSettings,
	listModels *application.ListModels,
	listProfiles *application.ListProfiles,
	listRuntimes *application.ListRuntimes,
) *Handlers {
	return &Handlers{getSettings: getSettings, update: update, listModels: listModels, listProfiles: listProfiles, listRuntimes: listRuntimes}
}

// WithNotifier makes the handlers announce every saved change to notifier and returns them.
func (h *Handlers) WithNotifier(notifier outbound.ChangeNotifierPort) *Handlers {
	h.notifier = notifier
	return h
}

// WithSubscriptionSessions shows the CLI sign-in of each runtime with a subscription and returns the handlers.
func (h *Handlers) WithSubscriptionSessions(sessions *application.SubscriptionSessions) *Handlers {
	h.sessions = sessions
	return h
}

// WithRuntimeRescan lets the agent card probe the installed agents again and returns the handlers.
func (h *Handlers) WithRuntimeRescan(rescan *application.RescanRuntimes) *Handlers {
	h.rescan = rescan
	return h
}

// WithModelCatalog lets the bar show the stored state of the model list (its notice of a failed refresh) and refresh
// the list on request. Either may be nil; the bar then does without that part. It returns the handlers.
func (h *Handlers) WithModelCatalog(status *application.GetModelCatalogStatus, refresh *application.RefreshModelCatalog) *Handlers {
	h.catalogStatus = status
	h.refreshModels = refresh
	return h
}

// Mount registers the htmx fragments and the JSON API on r.
//
//	GET  /agent-settings/bar             the agent bar (loaded by the shell on page load)
//	POST /agent-settings/runtime         change the runtime (form: value)
//	POST /agent-settings/model           change the model (form: value)
//	POST /agent-settings/profile         change the profile (form: value)
//	POST /agent-settings/thinking        change the reasoning level (form: value)
//	POST /agent-settings/models/refresh  list the models of the selected agent again and answer the bar
//	GET  /agent-settings/runtime-card    the agent card of the settings screen
//	POST /agent-settings/runtime-card    change the runtime from the card (form: value)
//	POST /agent-settings/runtime-card/rescan  probe the installed agents again
//	GET  /agent-settings/limits          the resource limits card
//	POST /agent-settings/limits/memory   RAM cap in MiB (form: value)
//	POST /agent-settings/limits/cpu      CPU cap in percent (form: value)
//	POST /agent-settings/limits/enabled  master switch (form: enabled, present when on)
//	GET  /agent-settings/prompt          the first-run agent prompt (only with WithAgentPrompt)
//	POST /agent-settings/prompt          store the agent picked in the prompt (form: runtime)
func (h *Handlers) Mount(r chi.Router) {
	r.Get(components.BarPath, h.bar)
	r.Post("/agent-settings/runtime", h.changeBar(changeRuntime))
	r.Post("/agent-settings/model", h.changeBar(changeModel))
	r.Post("/agent-settings/profile", h.changeBar(changeProfile))
	r.Post("/agent-settings/thinking", h.changeBar(changeThinking))
	r.Post(components.ModelsRefreshPath, h.refreshModelsBar)
	r.Get(components.RuntimeCardPath, h.runtimeCardFragment)
	r.Post(components.RuntimeCardPath, h.changeRuntimeCard)
	r.Post(components.RuntimeRescanPath, h.rescanRuntimeCard)
	h.mountSubscriptionSessions(r)
	r.Get(components.LimitsPath, h.limits)
	r.Post("/agent-settings/limits/memory", h.changeLimits(changeMemoryLimitForm))
	r.Post("/agent-settings/limits/cpu", h.changeLimits(changeCPULimitForm))
	r.Post("/agent-settings/limits/enabled", h.changeLimits(changeLimitsEnabledForm))
	if h.isAgentChosen != nil && h.chooseAgent != nil {
		r.Get(components.AgentPromptPath, h.showAgentPrompt)
		r.Post(components.AgentPromptPath, h.chooseAgentPrompt)
	}
	h.mountAPI(r)
}

// ResourcesSection is the "resources" section of the settings screen, with the given label.
func (h *Handlers) ResourcesSection(label func(ctx context.Context) string) pages.SettingsSection {
	return pages.SettingsSection{
		ID:      "resources",
		Label:   label,
		Content: h.limitsCard,
	}
}

// bar renders the agent bar from the stored settings and the option lists.
func (h *Handlers) bar(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, components.AgentSettingsBar(state.Bar(r.Context(), h.barData(r.Context())))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// barData reads everything the bar shows. A failed read is kept as its message, so only that part of
// the bar shows the error.
func (h *Handlers) barData(ctx context.Context) state.BarData {
	settings, err := h.getSettings.Execute(ctx)
	if err != nil {
		return state.BarData{SettingsErr: err.Error()}
	}
	data := state.BarData{Settings: dto.FromAgentSettings(settings), Runtimes: dto.RuntimeIDs(h.listRuntimes.Execute(ctx))}
	available, err := h.listModels.Execute(ctx)
	switch {
	case errors.Is(err, agenterrors.ErrCatalogPending):
		data.ModelsPending = true
	case err != nil:
		data.ModelsErr = err.Error()
	}
	for _, model := range available {
		data.Models = append(data.Models, dto.FromModelRef(model))
	}
	data.ModelsRefresh = h.refreshModels != nil
	data.ModelsLastError = h.lastModelsError(ctx, settings, data)
	levels, err := dto.ThinkingLevelIDs(data.Settings.Runtime)
	if err != nil {
		data.LevelsErr = err.Error()
	}
	data.Levels = levels
	catalog, err := h.listProfiles.Execute(ctx)
	if err != nil {
		data.ProfilesErr = err.Error()
	}
	data.Profiles = dto.FromProfileCatalog(catalog)
	return data
}

// lastModelsError is the message of the last refresh that failed, read only when a list is shown: a failure with no
// list is already the model selector's error. A failed read of the status is logged and leaves no notice.
func (h *Handlers) lastModelsError(ctx context.Context, settings models.AgentSettings, data state.BarData) string {
	if h.catalogStatus == nil || settings.Runtime == nil || data.ModelsPending || data.ModelsErr != "" {
		return ""
	}
	status, err := h.catalogStatus.Execute(ctx, *settings.Runtime)
	if err != nil {
		web.LogError(ctx, "could not read the model catalog status of the bar", err)
		return ""
	}
	return status.LastError
}

// refreshModelsBar lists the models of the selected agent again, waiting for the answer, and returns the bar. A
// failed listing is stored by the use case: it keeps the last good list and shows in the bar as its notice or error.
func (h *Handlers) refreshModelsBar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.refreshModels != nil {
		// A failed read of the settings is not repeated here: the bar below shows it.
		if settings, err := h.getSettings.Execute(ctx); err == nil && settings.Runtime != nil {
			h.refreshModels.ExecuteRuntime(ctx, *settings.Runtime)
		}
	}
	web.Render(w, r, http.StatusOK, components.AgentSettingsBar(state.Bar(ctx, h.barData(ctx)))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// changeBar applies one change of the bar. The response is always the bar, read again from the store,
// so a rejected change shows the stored value. A rejected change also adds a notification.
//
// The response is 200 with the notification out of band: htmx swaps only successful responses by
// default, so an error status would hide both the new bar and the message.
func (h *Handlers) changeBar(apply func(dto.AgentSettingsDTO, string) dto.AgentSettingsDTO) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		notice := h.applyChange(ctx, func(current dto.AgentSettingsDTO) dto.AgentSettingsDTO {
			return apply(current, r.PostForm.Get("value"))
		})
		props := state.Bar(ctx, h.barData(ctx))
		web.Render(w, r, http.StatusOK, components.BarResponse(props, notice, noticeID())) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
	}
}

// applyChange saves the settings produced by patch from the current ones. It returns the message
// of the failure, or "" when the change was saved.
func (h *Handlers) applyChange(ctx context.Context, patch func(dto.AgentSettingsDTO) dto.AgentSettingsDTO) string {
	h.changeMu.Lock()
	defer h.changeMu.Unlock()
	current, err := h.getSettings.Execute(ctx)
	if err != nil {
		return err.Error()
	}
	settings, err := patch(dto.FromAgentSettings(current)).ToAgentSettings()
	if err != nil {
		return err.Error()
	}
	if _, err := h.update.Execute(ctx, settings); err != nil {
		return err.Error()
	}
	if h.notifier != nil {
		h.notifier.SettingsChanged()
	}
	return ""
}

// limits renders the resource limits card.
func (h *Handlers) limits(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, h.limitsCard(r.Context()))
}

// limitsCard is the card for the context: the stored values, or the read error.
func (h *Handlers) limitsCard(ctx context.Context) templ.Component {
	return components.ResourceLimitsCard(state.Limits(ctx, h.limitsData(ctx, ""))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

func (h *Handlers) limitsData(ctx context.Context, notice string) state.LimitsData {
	settings, err := h.getSettings.Execute(ctx)
	if err != nil {
		return state.LimitsData{Err: err.Error(), Notice: notice}
	}
	return state.LimitsData{Settings: dto.FromAgentSettings(settings), Notice: notice}
}

// changeLimits applies one change of the card and renders the card again. A rejected change keeps
// the stored values and shows its message above the controls.
func (h *Handlers) changeLimits(apply func(dto.AgentSettingsDTO, url.Values) dto.AgentSettingsDTO) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		notice := h.applyChange(ctx, func(current dto.AgentSettingsDTO) dto.AgentSettingsDTO {
			return apply(current, r.PostForm)
		})
		web.Render(w, r, http.StatusOK, components.ResourceLimitsCard(state.Limits(ctx, h.limitsData(ctx, notice)))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
	}
}

func changeMemoryLimitForm(current dto.AgentSettingsDTO, form url.Values) dto.AgentSettingsDTO {
	return changeMemoryLimit(current, form.Get("value"))
}

func changeCPULimitForm(current dto.AgentSettingsDTO, form url.Values) dto.AgentSettingsDTO {
	return changeCPULimit(current, form.Get("value"))
}

// changeLimitsEnabledForm reads the switch: the checkbox sends its field only when it is checked.
func changeLimitsEnabledForm(current dto.AgentSettingsDTO, form url.Values) dto.AgentSettingsDTO {
	return changeLimitsEnabled(current, form.Has("enabled"))
}

// noticeID returns a fresh id for an out-of-band notification.
func noticeID() string {
	return "agent-settings-notice-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// RuntimeCard is the agent card for the context: the stored agent and the installed ones, or the read error.
func (h *Handlers) RuntimeCard(ctx context.Context) templ.Component {
	return h.runtimeCard(ctx, "")
}

// runtimeCard composes the agent card with notice, the one place that renders it for every route.
func (h *Handlers) runtimeCard(ctx context.Context, notice string) templ.Component {
	return components.RuntimeCard(state.RuntimeCard(ctx, h.runtimeCardData(ctx, notice))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

func (h *Handlers) runtimeCardFragment(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, h.runtimeCard(r.Context(), ""))
}

func (h *Handlers) runtimeCardData(ctx context.Context, notice string) state.RuntimeCardData {
	settings, err := h.getSettings.Execute(ctx)
	if err != nil {
		return state.RuntimeCardData{Err: err.Error(), Notice: notice}
	}
	return state.RuntimeCardData{
		Settings: dto.FromAgentSettings(settings),
		Runtimes: dto.RuntimeIDs(h.listRuntimes.Execute(ctx)),
		Notice:   notice,
	}
}

// changeRuntimeCard stores the agent picked in the card and answers the card read again from the store. The empty
// choice only clears the stored agent: the list of installed agents is read on every answer.
func (h *Handlers) changeRuntimeCard(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	notice := h.applyChange(ctx, func(current dto.AgentSettingsDTO) dto.AgentSettingsDTO {
		return changeRuntime(current, r.PostForm.Get("value"))
	})
	web.Render(w, r, http.StatusOK, h.runtimeCard(ctx, notice))
}

// rescanRuntimeCard probes the installed agents again and answers the card.
func (h *Handlers) rescanRuntimeCard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.rescan != nil {
		h.rescan.Execute(ctx)
	}
	web.Render(w, r, http.StatusOK, h.runtimeCard(ctx, ""))
}
