//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountPermissions registers the permissions endpoints: the body the screen polls, and the two answers of the user. The
// answers are the user's alone: the app's cross-site guard refuses a write from another site before it reaches them, and
// the bots cannot reach the app's own addresses (see netguard).
func (h *Handlers) mountPermissions(r chi.Router) {
	r.Get(state.PermissionsPanelPath, h.permissionsPanel)
	r.Post("/bots/permissions/requests/{id}/decision", h.decidePermission)
	r.Post("/bots/permissions/grants/{id}/revoke", h.revokePermission)
}

// PermissionsPage is the permissions tab: the shell with the permissions section open.
func (h *Handlers) PermissionsPage(ctx context.Context) templ.Component {
	return h.sectionPage(ctx, state.SectionPermissions)
}

// permissionsScreen loads the requests and the grants. A failure to read them is shown in the screen.
func (h *Handlers) permissionsScreen(ctx context.Context, screen state.PermissionsScreen) state.PermissionsScreen {
	view, err := h.uc.ListPermissions.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
		return screen
	}
	screen.Open = permissionRows(view.Open, view.BotNames)
	screen.Decided = permissionRows(view.Decided, view.BotNames)
	screen.Grants = grantRows(view.Grants, view.BotNames)
	return screen
}

// permissionsPanel answers the poll with the body of the screen. A failed read is answered with the notice place too, so the
// failure is shown: the body alone would show empty lists as if there were no requests. A good poll leaves the notice alone.
func (h *Handlers) permissionsPanel(w http.ResponseWriter, r *http.Request) {
	screen := h.permissionsScreen(r.Context(), state.PermissionsScreen{})
	if screen.Failure != "" {
		web.Render(w, r, http.StatusOK, components.PermissionsAnswer(screen))
		return
	}
	web.Render(w, r, http.StatusOK, components.PermissionsBody(screen))
}

// permissionsChangedTrigger is the HX-Trigger of every answer: the event is fired on the body itself, not on the answering
// button, so it still reaches the body when the button has left the DOM before the answer arrives.
const permissionsChangedTrigger = `{"` + state.PermissionsChangedEvent + `":{"target":"#` + state.PermissionsBodyID + `"}}`

// answerPermissions writes the answer of an action: its notice, out of band, and the event that makes the body fetch the lists
// again. The answer never carries the lists, so an answer that arrives late cannot morph an older state back into the screen.
func answerPermissions(w http.ResponseWriter, r *http.Request, screen state.PermissionsScreen) {
	w.Header().Set("HX-Trigger", permissionsChangedTrigger)
	web.Render(w, r, http.StatusOK, components.PermissionsActionAnswer(screen))
}

// decidePermission records the user's answer to one request and answers with its notice.
func (h *Handlers) decidePermission(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var screen state.PermissionsScreen
	decision := outbound.PermissionDecision(r.PostForm.Get("decision"))
	if err := h.uc.DecidePermission.Execute(ctx, chi.URLParam(r, "id"), decision); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticePermissionDecided
	}
	answerPermissions(w, r, screen)
}

// revokePermission removes one grant and answers with its notice.
func (h *Handlers) revokePermission(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var screen state.PermissionsScreen
	if err := h.uc.RevokePermission.Execute(ctx, chi.URLParam(r, "id")); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticePermissionRevoked
	}
	answerPermissions(w, r, screen)
}

// permissionRows maps the requests of the book to the rows of the screen.
func permissionRows(requests []outbound.PermissionRequest, names map[string]string) []state.PermissionRow {
	rows := make([]state.PermissionRow, 0, len(requests))
	for _, request := range requests {
		target, scope := requestTarget(request.Action, request.Target)
		rows = append(rows, state.PermissionRow{
			ID:            request.ID,
			BotName:       botName(names, request.Actor),
			Action:        request.Action,
			Target:        target,
			Summary:       request.Summary,
			Detail:        request.Detail,
			OnceScope:     scope,
			AlwaysOffered: !guard.OnceOnlyRequest(guard.Action(request.Action), request.Target),
			Decision:      string(request.Decision),
			DecidedBy:     request.DecidedBy,
			CreatedAt:     stamp(request.CreatedAt),
			DecidedAt:     stamp(request.DecidedAt),
		})
	}
	return rows
}

// requestTarget splits the target of a request for the screen: the request itself, and what a one-time answer covers beyond
// it. An http request and a tool call have more than their target (see guard.HTTPRequestTarget and guard.ToolRequestTarget).
func requestTarget(action string, target string) (string, string) {
	if action != string(guard.ActionHTTPRequest) && action != string(guard.ActionTool) {
		return target, ""
	}
	return guard.HTTPRequestBase(target), guard.HTTPRequestDetail(target)
}

// grantRows maps the grants of the book to the rows of the screen.
func grantRows(grants []outbound.PermissionGrant, names map[string]string) []state.GrantRow {
	rows := make([]state.GrantRow, 0, len(grants))
	for _, grant := range grants {
		target, scope := requestTarget(grant.Action, grant.Target)
		rows = append(rows, state.GrantRow{
			ID:        grant.ID,
			BotName:   botName(names, grant.Actor),
			Action:    grant.Action,
			Target:    target,
			OnceScope: scope,
			Once:      grant.Once,
			Ignored:   guard.IgnoredGrant(guard.Action(grant.Action), grant.Target, grant.Once),
			DecidedBy: grant.DecidedBy,
			CreatedAt: stamp(grant.CreatedAt),
		})
	}
	return rows
}

// botName is the name of the bot that asked, or its id when the bot no longer exists.
func botName(names map[string]string, actor string) string {
	if name, ok := names[actor]; ok && name != "" {
		return name
	}
	return actor
}

// stamp formats a time of the screens; a zero time is empty.
func stamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Local().Format("2006-01-02 15:04")
}
