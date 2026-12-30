// Package inbound holds the HTTP adapter of the bots module: the screens of bots, providers, memory, skills and the
// permission requests, and the htmx endpoints that change them. Every answer is a screen or a fragment with status 200;
// a malformed form is the only 400. The screens are dock tabs (the Page functions) and each action replaces its host.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// UseCases are the use cases the handlers call.
type UseCases struct {
	ListBots      *application.ListBots
	GetBot        *application.GetBot
	CreateBot     *application.CreateBot
	UpdateBot     *application.UpdateBot
	DeleteBot     *application.DeleteBot
	ListProviders *application.ListProviders
	// ListProviderModels lists the models a provider offers to the form's model selects.
	ListProviderModels *application.ListProviderModels
	// CachedProviderModels reads the listings at hand, so the form shows them at once without asking the provider.
	CachedProviderModels *application.CachedProviderModels
	CreateProvider       *application.CreateProvider
	UpdateProvider       *application.UpdateProvider
	DeleteProvider       *application.DeleteProvider
	ListMemories         *application.ListMemories
	// ListKnowledge lists the sources a bot keeps; KnowledgeJobs holds the background ingests of files and folders.
	ListKnowledge *application.ListKnowledge
	KnowledgeJobs *application.KnowledgeJobs
	SaveMemory    *application.SaveMemory
	UpdateMemory  *application.UpdateMemory
	DeleteMemory  *application.DeleteMemory
	ListSkills    *application.ListSkills
	GetSkill      *application.GetSkill
	CreateSkill   *application.CreateSkill
	UpdateSkill   *application.UpdateSkill
	DeleteSkill   *application.DeleteSkill
	// The schedules of a bot: the screen, its actions and its run history.
	Schedules application.ScheduleUseCases
	// The change history of a bot: what it changed in its memory and skills, and the undo of one change.
	ListChanges  *application.ListChanges
	RevertChange *application.RevertChange
	// The chat of a bot: its conversations, the messages it sends, and the answers it stops.
	Chats *application.ChatTurns
	// The permissions screen, the web search screen and the network exceptions of a bot.
	ListPermissions  *application.ListPermissions
	DecidePermission *application.DecidePermission
	RevokePermission *application.RevokePermission
	// Workspaces are the workspaces the user assigns to a bot in its settings.
	Workspaces *application.WorkspaceAccess
	// LocalSearch is the managed search instance the web search tab shows and refreshes.
	LocalSearch          outbound.LocalSearchState
	SetLocalSearch       *application.SetLocalSearch
	GetWebSearch         *application.GetWebSearch
	SaveWebSearch        *application.SaveWebSearch
	DeleteWebSearch      *application.DeleteWebSearch
	ListFetchExceptions  *application.ListFetchExceptions
	AddFetchException    *application.AddFetchException
	DeleteFetchException *application.DeleteFetchException
	// The MCP servers of a bot: the screen's use cases.
	ListMCPServers  *application.ListMCPServers
	AddMCPServer    *application.AddMCPServer
	EditMCPServer   *application.EditMCPServer
	RemoveMCPServer *application.RemoveMCPServer
	TestMCPServer   *application.TestMCPServer
	MarkMCPTools    *application.MarkMCPTools
	// The CLI sign-in of the subscription providers.
	SubscriptionStatus      *application.SubscriptionStatus
	EnsureSubscriptionLogin *application.EnsureSubscriptionLogin
	StartSubscriptionLogin  *application.StartSubscriptionLogin
	CancelSubscriptionLogin *application.CancelSubscriptionLogin
	SubmitSubscriptionCode  *application.SubmitSubscriptionCode
	// The first-run dialog of the managed search instance: the stored answer, and the store of the answer of the dialog.
	GetSearchConsent    *application.GetLocalSearchConsent
	ChooseSearchConsent *application.ChooseLocalSearch
	// FirstRunGate tells whether the questions asked before the search dialog are settled. Nil asks no earlier question.
	FirstRunGate FirstRunGate
	// Logger reports the reads of the dialog that fail. Nil uses the default logger.
	Logger *slog.Logger
}

// FirstRunGate tells whether the first-run questions asked before the search dialog are settled: the mode is chosen, and the
// agent question is settled. The composition root answers it from the other modules, so this module never imports them.
type FirstRunGate interface {
	EarlierQuestionsSettled(ctx context.Context) (bool, error)
}

// Handlers serves the bots screens and their actions.
type Handlers struct {
	uc UseCases
}

// NewHandlers builds the handlers over the use cases.
func NewHandlers(uc UseCases) *Handlers { return &Handlers{uc: uc} }

// Mount registers the htmx endpoints of the screens. The screens themselves are dock tabs (see the Page functions).
//
//	GET  /bots/providers/editor            the screen with the editor open: a new one, or a stored one (?id=)
//	POST /bots/providers/save              create the provider, or update it when the form carries an id
//	POST /bots/providers/{id}/delete       delete the provider (refused while a bot uses it)
//	GET  /bots/providers/{id}/session      the CLI session of a subscription provider (polled while it signs in)
//	POST /bots/providers/{id}/session/login    sign in again: start the CLI login
//	POST /bots/providers/{id}/session/cancel   cancel the running sign-in
//	POST /bots/providers/{id}/session/code     send the code pasted from the browser
//
// The bot, memory, skill and MCP server endpoints are mounted by mountBots, mountMemory, mountSkills and mountMCP (see their files).
func (h *Handlers) Mount(r chi.Router) {
	r.Get(state.ProviderEditorPath, h.providerEditor)
	r.Post(state.ProviderSavePath, h.saveProvider)
	r.Post("/bots/providers/{id}/delete", h.deleteProvider)
	r.Get(state.ProviderSessionPathPattern, h.providerSession)
	r.Post(state.ProviderSessionLoginPathPattern, h.startProviderLogin)
	r.Post(state.ProviderSessionCancelPathPattern, h.cancelProviderLogin)
	r.Post(state.ProviderSessionCodePathPattern, h.submitProviderCode)
	h.mountShell(r)
	h.mountBots(r)
	h.mountMemory(r)
	h.mountKnowledge(r)
	h.mountSkills(r)
	h.mountSchedules(r)
	h.mountChanges(r)
	h.mountChat(r)
	h.mountPermissions(r)
	h.mountWeb(r)
	h.mountSearchConsent(r)
	h.mountMCP(r)
}

// ProvidersPage is the providers tab: the shell with the providers section open.
func (h *Handlers) ProvidersPage(ctx context.Context) templ.Component {
	return h.sectionPage(ctx, state.SectionProviders)
}

// providersScreen loads the list. A failure to read a list is shown in the screen, which keeps the other parts.
func (h *Handlers) providersScreen(ctx context.Context, screen state.ProvidersScreen) state.ProvidersScreen {
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	inUse := map[string]bool{}
	bots, err := h.uc.ListBots.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	for _, bot := range bots {
		inUse[bot.Chat().ProviderID] = true
		inUse[bot.Embedding().ProviderID] = true
	}
	// The CLI session of each subscription kind is read once for the whole list, at the same time (see ExecuteKinds).
	kinds := make([]models.ProviderKind, 0, len(providers))
	for _, provider := range providers {
		if models.IsSubscription(provider.Kind()) {
			kinds = append(kinds, provider.Kind())
		}
	}
	sessions := h.uc.SubscriptionStatus.ExecuteKinds(ctx, kinds)
	screen.Rows = make([]state.ProviderRow, 0, len(providers))
	for _, provider := range providers {
		row := providerRow(provider, inUse[provider.ID()])
		if models.IsSubscription(provider.Kind()) {
			result := sessions[provider.Kind()]
			session := sessionState(provider.ID(), result.Session, result.Err)
			row.Session = &session
		}
		screen.Rows = append(screen.Rows, row)
	}
	return screen
}

// providerEditor answers the screen with the editor open: a blank one, or the stored provider without its secret.
func (h *Handlers) providerEditor(w http.ResponseWriter, r *http.Request) {
	form := state.ProviderForm{}
	if id := r.URL.Query().Get("id"); id != "" {
		provider, found, err := h.findProvider(r.Context(), id)
		switch {
		case err != nil:
			form.Failure = err.Error()
		case !found:
			form.Failure = berrors.ErrProviderNotFound.Error()
		default:
			form = providerForm(provider)
		}
	}
	web.Render(w, r, http.StatusOK, components.Providers(h.providersScreen(r.Context(), state.ProvidersScreen{Editor: &form})))
}

// saveProvider creates or updates a provider and answers with the whole screen. A refused save keeps the editor open with
// what was typed; the secret field is never refilled.
func (h *Handlers) saveProvider(w http.ResponseWriter, r *http.Request) {
	form, err := dto.DecodeProviderForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	var screen state.ProvidersScreen
	var saved models.Provider
	if form.ID == "" {
		saved, err = h.uc.CreateProvider.Execute(r.Context(), form.Input())
	} else {
		saved, err = h.uc.UpdateProvider.Execute(r.Context(), form.ID, form.Input())
	}
	if err != nil {
		editor := h.editorAfterFailure(r.Context(), form)
		screen = state.ProvidersScreen{Editor: &editor, Failure: err.Error()}
	} else {
		screen = state.ProvidersScreen{Notice: state.NoticeProviderSaved}
		// A subscription provider with no session signs in by itself; the saved provider stays saved either way.
		if ensureErr := h.uc.EnsureSubscriptionLogin.Execute(r.Context(), saved.ID()); ensureErr != nil {
			screen.Failure = ensureErr.Error()
		}
	}
	web.Render(w, r, http.StatusOK, components.Providers(h.providersScreen(r.Context(), screen)))
}

// deleteProvider removes a provider no bot uses and answers with the whole screen.
func (h *Handlers) deleteProvider(w http.ResponseWriter, r *http.Request) {
	var screen state.ProvidersScreen
	if err := h.uc.DeleteProvider.Execute(r.Context(), chi.URLParam(r, "id")); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeProviderDeleted
	}
	web.Render(w, r, http.StatusOK, components.Providers(h.providersScreen(r.Context(), screen)))
}

// editorAfterFailure keeps the form the user sent. For an existing provider the stored key is still reported, so the
// editor says what is stored without showing it.
func (h *Handlers) editorAfterFailure(ctx context.Context, form dto.ProviderForm) state.ProviderForm {
	editor := state.ProviderForm{
		ID: form.ID, Name: form.Name, Kind: form.Kind, Credential: form.Credential, BaseURL: form.BaseURL, ClearSecret: form.ClearSecret,
	}
	if form.ID != "" {
		if provider, found, err := h.findProvider(ctx, form.ID); err == nil && found {
			editor.HasSecret = provider.HasSecret()
		}
	}
	return editor
}

// findProvider looks the provider up in the list. A missing one is not an error.
func (h *Handlers) findProvider(ctx context.Context, id string) (models.Provider, bool, error) {
	providers, err := h.uc.ListProviders.Execute(ctx)
	if err != nil {
		return models.Provider{}, false, fmt.Errorf("find provider: %w", err)
	}
	for _, provider := range providers {
		if provider.ID() == id {
			return provider, true, nil
		}
	}
	return models.Provider{}, false, nil
}

// providerRow is the list view of a provider. It reads only whether a secret is stored.
func providerRow(provider models.Provider, inUse bool) state.ProviderRow {
	return state.ProviderRow{
		ID:         provider.ID(),
		Name:       provider.Name(),
		Kind:       string(provider.Kind()),
		Credential: string(provider.Credential()),
		BaseURL:    provider.BaseURL(),
		HasSecret:  provider.HasSecret(),
		Retired:    provider.Retired(),
		InUse:      inUse,
	}
}

// providerForm is the editor of a stored provider. The secret is never copied into it.
func providerForm(provider models.Provider) state.ProviderForm {
	return state.ProviderForm{
		ID:         provider.ID(),
		Name:       provider.Name(),
		Kind:       string(provider.Kind()),
		Credential: string(provider.Credential()),
		BaseURL:    provider.BaseURL(),
		HasSecret:  provider.HasSecret(),
	}
}

// firstFailure keeps the first failure of a screen; the later ones are the same problem seen again.
func firstFailure(current string, err error) string {
	if current != "" {
		return current
	}
	return err.Error()
}
