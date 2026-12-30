//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountBots registers the endpoints of the bots list and detail. Every answer is the whole screen it belongs to.
//
//	GET  /bots/screen                 the list, without its editor
//	GET  /bots/editor                 the editor of a new bot, in the list
//	POST /bots/save                   create the bot the form describes
//	GET  /bots/bot/{id}/screen        the detail of one bot, without its editor
//	GET  /bots/bot/{id}/editor        the detail with the editor of the bot
//	POST /bots/bot/{id}/save          update the bot the form describes
//	POST /bots/bot/{id}/delete        delete the bot with its memory and schedules
//	GET  /bots/models                 the model select of one role of the form, with the models of its provider
func (h *Handlers) mountBots(r chi.Router) {
	r.Get(state.BotsScreenPath, h.botsScreenRoute)
	r.Get(state.BotEditorPath, h.newBotEditor)
	r.Post(state.BotSavePath, h.createBot)
	r.Get(state.BotModelsPath, h.botModels)
	r.Get("/bots/bot/{id}/screen", h.botScreenRoute)
	r.Get("/bots/bot/{id}/editor", h.editBot)
	r.Post("/bots/bot/{id}/save", h.updateBot)
	r.Post("/bots/bot/{id}/delete", h.deleteBot)
}

// BotsPage is the bots tab: the shell with the list of bots open.
func (h *Handlers) BotsPage(ctx context.Context) templ.Component {
	return h.sectionPage(ctx, state.SectionBots)
}

// BotPage is the tab of one bot as the dock opens it: its shell with the chat open, the first tab of the bot.
func (h *Handlers) BotPage(ctx context.Context, id string) templ.Component {
	return h.BotTabPage(ctx, id, state.BotTabChat, "")
}

// BotTabTitle is the title of the detail tab of one bot: its name, or the generic title when it cannot be read.
func (h *Handlers) BotTabTitle(ctx context.Context, id string) string {
	bot, err := h.uc.GetBot.Execute(ctx, id)
	if err != nil {
		return components.BotsTabTitle(ctx)
	}
	return bot.Name()
}

// botsScreen loads the list and the providers the editor offers. A failure to read one part is shown and keeps the rest.
func (h *Handlers) botsScreen(ctx context.Context, screen state.BotsScreen) state.BotsScreen {
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Providers = providerOptions(providers)
	names := providerNames(providers)
	bots, err := h.uc.ListBots.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Rows = make([]state.BotView, 0, len(bots))
	for _, bot := range bots {
		screen.Rows = append(screen.Rows, botView(bot, names))
	}
	return screen
}

// botDetail loads one bot for its page. A missing bot is shown as such, not as a failure.
func (h *Handlers) botDetail(ctx context.Context, id string, view state.BotDetail) state.BotDetail {
	view.ID = id
	if view.Deleted {
		return view
	}
	exceptions, err := h.exceptionRows(ctx, id)
	if err != nil {
		view.Failure = firstFailure(view.Failure, err)
		view.ExceptionsUnreadable = true
	}
	view.Exceptions = exceptions
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		view.Failure = firstFailure(view.Failure, err)
	}
	view.Providers = providerOptions(providers)
	bot, err := h.uc.GetBot.Execute(ctx, id)
	switch {
	case errors.Is(err, berrors.ErrBotNotFound):
		view.Missing = true
	case err != nil:
		view.Failure = firstFailure(view.Failure, err)
	default:
		view.Bot = botView(bot, providerNames(providers))
	}
	return view
}

// botsScreenRoute answers the list without its editor.
func (h *Handlers) botsScreenRoute(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, components.Bots(h.botsScreen(r.Context(), state.BotsScreen{})))
}

// withListsAtHand fills the model lists of the form's providers that are already at hand, so the form shows them at once. A list
// that is not at hand stays to be asked by the form, as before. It never asks a provider.
func (h *Handlers) withListsAtHand(ctx context.Context, form *state.BotForm) {
	if form.ChatProviderID != "" {
		form.ChatModels, form.ChatListed = h.uc.CachedProviderModels.Execute(ctx, form.ChatProviderID, false)
	}
	if form.EmbeddingProviderID != "" {
		form.EmbeddingModels, form.EmbeddingListed = h.uc.CachedProviderModels.Execute(ctx, form.EmbeddingProviderID, true)
	}
}

// botModels answers the model field of one role (chat or embeddings) of the bot form with the models of the provider the form
// names. The page asks it once it has loaded, and each provider change asks it again; a listing that fails is shown in the field.
func (h *Handlers) botModels(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	role := query.Get("role")
	if role != "chat" && role != "embedding" {
		http.Error(w, "unknown model role", http.StatusBadRequest)
		return
	}
	field := state.ModelField{
		Key:        query.Get("key"),
		Role:       role,
		ProviderID: strings.TrimSpace(query.Get(role + "_provider")),
		Value:      strings.TrimSpace(query.Get(role + "_model")),
	}
	if field.ProviderID != "" {
		ids, err := h.uc.ListProviderModels.Execute(r.Context(), field.ProviderID, role == "embedding")
		if err != nil {
			field.Failure = err.Error()
		}
		field.Models = ids
	}
	web.Render(w, r, http.StatusOK, components.BotModelField(field))
}

// newBotEditor answers the list with the blank editor of a new bot. No toolset is on by default.
func (h *Handlers) newBotEditor(w http.ResponseWriter, r *http.Request) {
	editor := botFormOf(dto.BotForm{}, false)
	h.withListsAtHand(r.Context(), &editor)
	web.Render(w, r, http.StatusOK, components.Bots(h.botsScreen(r.Context(), state.BotsScreen{Editor: &editor})))
}

// createBot creates the bot. A refused one keeps the editor open with what was typed; the directory refusal of the use case
// is shown there.
func (h *Handlers) createBot(w http.ResponseWriter, r *http.Request) {
	form, err := dto.DecodeBotForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var screen state.BotsScreen
	if _, err := h.uc.CreateBot.Execute(ctx, form.Input()); err != nil {
		editor := botFormOf(form, false)
		h.withListsAtHand(ctx, &editor)
		screen = state.BotsScreen{Editor: &editor, Failure: refusalText(ctx, err)}
	} else {
		screen = state.BotsScreen{Notice: state.NoticeBotCreated}
	}
	web.Render(w, r, http.StatusOK, components.Bots(h.botsScreen(ctx, screen)))
}

// botScreenRoute answers the detail of one bot without its editor.
func (h *Handlers) botScreenRoute(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.BotDetail(h.botDetail(r.Context(), id, state.BotDetail{})))
}

// editBot answers the detail with the editor of the stored bot. Its secret-free fields are the ones the form shows.
func (h *Handlers) editBot(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	view := h.withStoredEditor(ctx, id, h.botDetail(ctx, id, state.BotDetail{}))
	web.Render(w, r, http.StatusOK, components.BotDetail(view))
}

// withStoredEditor opens the editor of the stored bot in the view, with the values the bot stores. The view is kept as it is when
// the bot is missing or cannot be read, and a failure to read its workspaces becomes its failure. The view must already carry the
// stored bot (botDetail).
func (h *Handlers) withStoredEditor(ctx context.Context, id string, view state.BotDetail) state.BotDetail {
	if view.Missing || view.Deleted || view.Failure != "" {
		return view
	}
	editor := botFormOfView(view.Bot)
	h.withListsAtHand(ctx, &editor)
	assigned, err := h.uc.Workspaces.Assigned(ctx, id)
	if err == nil {
		err = h.editorWorkspaces(ctx, &editor, assigned)
	}
	if err != nil {
		view.Failure = firstFailure(view.Failure, err)
		return view
	}
	view.Editor = &editor
	return view
}

// updateBot saves the edited bot. A refused save keeps the editor open with what was typed.
func (h *Handlers) updateBot(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	form, err := dto.DecodeBotForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var view state.BotDetail
	access, err := form.WorkspaceAccess()
	if err == nil {
		// The workspaces are checked before the bot is saved, so a refused one changes nothing.
		err = h.uc.Workspaces.Check(ctx, access)
	}
	saved := false
	if err == nil {
		_, err = h.uc.UpdateBot.Execute(ctx, id, form.Input())
		saved = err == nil
	}
	if err == nil {
		err = h.uc.Workspaces.Replace(ctx, id, access)
	}
	if err != nil {
		view.Failure = failureOfSave(ctx, saved, err)
		editor := botFormOf(form, true)
		h.withListsAtHand(ctx, &editor)
		if werr := h.failedSaveEditor(ctx, &editor, access); werr != nil {
			view.Failure = firstFailure(view.Failure, werr)
		} else {
			view.Editor = &editor
		}
	} else {
		view.Notice = state.NoticeBotSaved
		// The form stays open with what was stored: the settings tab is the form, not a summary of it.
		view = h.withStoredEditor(ctx, id, h.botDetail(ctx, id, view))
	}
	h.renderBotChange(w, r, id, view)
}

// failedSaveEditor fills the workspace boxes of the editor of a refused save. When they cannot be read it fails, and the editor
// must not be shown: a form without the boxes would send an empty assignment on resubmit, and that would clear the bot's
// workspaces.
func (h *Handlers) failedSaveEditor(ctx context.Context, editor *state.BotForm, access []models.WorkspaceAccess) error {
	return h.editorWorkspaces(ctx, editor, access)
}

// failureOfSave is the failure of a refused save. The bot update and the workspace assignment are two writes: when the bot was
// saved and its workspaces were not, the failure says so, so the user saves the workspaces again.
func failureOfSave(ctx context.Context, saved bool, err error) string {
	if saved {
		return "the bot was saved, but its workspaces were not saved: " + refusalText(ctx, err)
	}
	return refusalText(ctx, err)
}

// refusalText is why a save was refused, in the language of the request: a folder the bot may not use is said in its own words.
func refusalText(ctx context.Context, err error) string {
	var refusal models.FolderRefusal
	if errors.As(err, &refusal) {
		return components.FolderRefusalWords(ctx, string(refusal.Reason), refusal.Path)
	}
	return err.Error()
}

// editorWorkspaces fills the workspace boxes of the editor: every registered workspace, ticked as the assignment says. A
// refused save passes the assignment the user sent, so the boxes keep what was ticked.
func (h *Handlers) editorWorkspaces(ctx context.Context, editor *state.BotForm, assigned []models.WorkspaceAccess) error {
	choices, err := h.uc.Workspaces.Choices(ctx)
	if err != nil {
		return fmt.Errorf("read the workspaces of the editor: %w", err)
	}
	on := make(map[string]models.WorkspaceAccess, len(assigned))
	for _, item := range assigned {
		on[item.WorkspaceID()] = item
	}
	editor.Workspaces = make([]state.WorkspaceOption, 0, len(choices))
	for _, choice := range choices {
		item, visible := on[choice.ID]
		editor.Workspaces = append(editor.Workspaces, state.WorkspaceOption{
			ID: choice.ID, Name: choice.Name, Path: choice.Path,
			Visible: visible, Write: visible && item.Write(), Refused: choice.Refused,
		})
	}
	return nil
}

// deleteBot removes the bot with its memory and schedules. A refused one shows the bot again with the reason.
func (h *Handlers) deleteBot(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	var view state.BotDetail
	if err := h.uc.DeleteBot.Execute(ctx, id); err != nil {
		view.Failure = err.Error()
	} else {
		// The ingests of the deleted bot stop with it: they store nothing for a bot that is gone.
		if h.uc.KnowledgeJobs != nil {
			h.uc.KnowledgeJobs.CancelBot(id)
		}
		view.Deleted = true
		view.Notice = state.NoticeBotDeleted
	}
	h.renderBotChange(w, r, id, view)
}

// renderBotChange answers a change made on a bot's page: the page, and the list's rows refreshed out of band. When the list
// cannot be read there are no rows to send, so the answer leaves the list on the screen as it is and reports the failure,
// instead of replacing the list with an empty one.
func (h *Handlers) renderBotChange(w http.ResponseWriter, r *http.Request, id string, view state.BotDetail) {
	ctx := r.Context()
	rows, err := h.botRows(ctx)
	if err != nil {
		view.Failure = firstFailure(view.Failure, err)
		web.Render(w, r, http.StatusOK, components.BotDetail(h.botDetail(ctx, id, view)))
		return
	}
	web.Render(w, r, http.StatusOK, components.BotDetailAnswer(h.botDetail(ctx, id, view), rows))
}

// botRows reads the rows of the bots list for an answer that refreshes it out of band. It fails when the providers or the bots
// cannot be read: the list has no rows it could show then.
func (h *Handlers) botRows(ctx context.Context) ([]state.BotView, error) {
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the providers of the list: %w", err)
	}
	bots, err := h.uc.ListBots.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the bots of the list: %w", err)
	}
	names := providerNames(providers)
	rows := make([]state.BotView, 0, len(bots))
	for _, bot := range bots {
		rows = append(rows, botView(bot, names))
	}
	return rows, nil
}

// botView is one bot as the screens show it. The provider names come from the list the caller loaded.
func botView(bot models.Bot, names map[string]string) state.BotView {
	toolsets := make([]string, 0, len(bot.Toolsets()))
	for _, toolset := range bot.Toolsets() {
		toolsets = append(toolsets, string(toolset))
	}
	view := state.BotView{
		ID:             bot.ID(),
		Name:           bot.Name(),
		SystemPrompt:   bot.SystemPrompt(),
		Paused:         bot.Paused(),
		ChatProviderID: bot.Chat().ProviderID,
		ChatProvider:   providerLabel(names, bot.Chat().ProviderID),
		ChatModel:      bot.Chat().Model,
		Effort:         string(bot.Effort()),
		Workdir:        bot.Workdir(),
		Toolsets:       toolsets,
	}
	if !bot.Embedding().IsZero() {
		view.EmbeddingProviderID = bot.Embedding().ProviderID
		view.EmbeddingProvider = providerLabel(names, bot.Embedding().ProviderID)
		view.EmbeddingModel = bot.Embedding().Model
	}
	return view
}

// botFormOf is the editor of a bot from the form the user sent, so a refused save keeps what was typed.
func botFormOf(form dto.BotForm, existing bool) state.BotForm {
	return state.BotForm{
		Existing:            existing,
		Name:                form.Name,
		SystemPrompt:        form.SystemPrompt,
		ChatProviderID:      form.ChatProviderID,
		ChatModel:           form.ChatModel,
		Effort:              form.Effort,
		EmbeddingProviderID: form.EmbeddingProviderID,
		EmbeddingModel:      form.EmbeddingModel,
		Workdir:             form.Workdir,
		Toolsets:            toolsetOptions(form.Toolsets),
		Paused:              form.Status == "paused",
	}
}

// botFormOfView is the editor of a stored bot, from its view.
func botFormOfView(view state.BotView) state.BotForm {
	return state.BotForm{
		Existing:            true,
		Name:                view.Name,
		SystemPrompt:        view.SystemPrompt,
		ChatProviderID:      view.ChatProviderID,
		ChatModel:           view.ChatModel,
		Effort:              view.Effort,
		EmbeddingProviderID: view.EmbeddingProviderID,
		EmbeddingModel:      view.EmbeddingModel,
		Workdir:             view.Workdir,
		Toolsets:            toolsetOptions(view.Toolsets),
		Paused:              view.Paused,
	}
}

// toolsetOptions lists every toolset, with the enabled ones checked, in the display order of the models.
func toolsetOptions(enabled []string) []state.ToolsetOption {
	on := make(map[string]bool, len(enabled))
	for _, value := range enabled {
		on[value] = true
	}
	options := make([]state.ToolsetOption, 0, len(models.Toolsets()))
	for _, toolset := range models.Toolsets() {
		options = append(options, state.ToolsetOption{Value: string(toolset), Checked: on[string(toolset)]})
	}
	return options
}

// providerOptions are the providers the selects offer.
func providerOptions(providers []models.Provider) []state.ProviderOption {
	options := make([]state.ProviderOption, 0, len(providers))
	for _, provider := range providers {
		options = append(options, state.ProviderOption{ID: provider.ID(), Name: provider.Name(), Embeddings: provider.SupportsEmbeddings()})
	}
	return options
}

// providerNames maps each provider id to its name.
func providerNames(providers []models.Provider) map[string]string {
	names := make(map[string]string, len(providers))
	for _, provider := range providers {
		names[provider.ID()] = provider.Name()
	}
	return names
}

// providerLabel is the name of a provider, or its id when the provider is not in the list.
func providerLabel(names map[string]string, id string) string {
	if name, ok := names[id]; ok {
		return name
	}
	return id
}
