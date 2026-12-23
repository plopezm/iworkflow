// Package inbound serves the relay nodes settings card.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/relay_nodes/application"
	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/relay_nodes/presentation/components"
	"iworkflow/internal/modules/relay_nodes/presentation/state"
)

// UseCases are the parts of the use cases the card needs.
type UseCases struct {
	Add        addNode
	List       listNodes
	Remove     removeNode
	SetEnabled enableNode
	Check      checkNodes
	Master     readMasterFingerprint
}

type readMasterFingerprint interface {
	Execute(ctx context.Context) (string, error)
}

type addNode interface {
	Execute(ctx context.Context, input application.AddNodeInput) (models.Node, error)
}

type listNodes interface {
	Execute(ctx context.Context) ([]models.Node, error)
}

type removeNode interface {
	Execute(ctx context.Context, id string) error
}

type enableNode interface {
	Execute(ctx context.Context, id string, enabled bool) error
}

type checkNodes interface {
	Execute(ctx context.Context) ([]models.Status, error)
}

// Handlers serves the card. It holds no business rule: it reads the form, calls a use case and renders.
type Handlers struct {
	uc     UseCases
	logger *slog.Logger
}

// NewHandlers builds the handlers. They discard the failures they swallow until WithLogger gives them a logger.
func NewHandlers(uc UseCases) *Handlers {
	return &Handlers{uc: uc, logger: slog.New(slog.DiscardHandler)}
}

// WithLogger sets where the card logs the failures it answers without an error: a failed probe pass at Warn, a failed
// read of the master identity at Warn, an identity that is not loaded at Debug (an expected state) and a failed action
// at Error. A nil logger keeps the discarding default.
func (h *Handlers) WithLogger(logger *slog.Logger) *Handlers {
	if logger != nil {
		h.logger = logger
	}
	return h
}

// Mount registers the card routes. The paths are the ones the components post to.
func (h *Handlers) Mount(r chi.Router) {
	r.Get("/relay/nodes", h.show)
	r.Post("/relay/nodes", h.add)
	r.Get("/relay/nodes/list", h.list)
	r.Post("/relay/nodes/{id}/delete", h.remove)
	r.Post("/relay/nodes/{id}/enabled", h.setEnabled)
}

func (h *Handlers) show(w http.ResponseWriter, r *http.Request) {
	h.renderCard(w, r, state.CardView{})
}

// add registers the node. A failure keeps what was typed so the user can correct it.
func (h *Handlers) add(w http.ResponseWriter, r *http.Request) {
	form, err := dto.DecodeAddNode(r)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	view := state.CardView{}
	if _, err := h.uc.Add.Execute(r.Context(), form.ToInput()); err != nil {
		view = state.CardView{Name: form.Name, Address: form.Address, Fingerprint: form.Fingerprint, Error: addErrorKey(err)}
		h.logStorageFailure("add", view.Error, err)
	}
	h.renderCard(w, r, view)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	err := h.uc.Remove.Execute(r.Context(), chi.URLParam(r, "id"))
	key := actionErrorKey(err)
	h.logStorageFailure("remove", key, err)
	h.renderCard(w, r, state.CardView{Error: key})
}

// setEnabled revokes or restores a node. Any value other than true or false is rejected before the use case runs.
func (h *Handlers) setEnabled(w http.ResponseWriter, r *http.Request) {
	enabled, err := dto.DecodeEnabled(r)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	err = h.uc.SetEnabled.Execute(r.Context(), chi.URLParam(r, "id"), enabled)
	key := actionErrorKey(err)
	h.logStorageFailure("set enabled", key, err)
	h.renderCard(w, r, state.CardView{Error: key})
}

// list answers the rows of the nodes; the polling list morphs them in place.
func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	rows, err := h.rows(r.Context(), true)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	web.Render(w, r, http.StatusOK, components.NodesRows(rows))
}

// renderCard answers with the whole card. view carries the typed values and the error of the action. It reads only the
// registry: probing is left to the polling list, so an action never waits for a slow or unreachable node.
func (h *Handlers) renderCard(w http.ResponseWriter, r *http.Request, view state.CardView) {
	rows, err := h.rows(r.Context(), false)
	if err != nil && view.Error == state.ErrNone {
		view.Error = state.ErrFailed
	}
	view.Rows = rows
	view.MasterFingerprint = h.masterFingerprint(r.Context())
	web.Render(w, r, http.StatusOK, components.NodesCard(view))
}

// masterFingerprint reads this PC's fingerprint for the card. Any failure leaves it empty, so the card says it is not
// available and the rest of the card still renders. An identity that is not loaded is the expected state of this PC and
// is logged at Debug; any other failure is logged at Warn. A card built without the use case is treated as not loaded.
func (h *Handlers) masterFingerprint(ctx context.Context) string {
	if h.uc.Master == nil {
		h.logger.Debug("relay master identity not loaded; the card says so", "error", nerrors.ErrMasterIdentityMissing)
		return ""
	}
	fingerprint, err := h.uc.Master.Execute(ctx)
	switch {
	case err == nil:
		return fingerprint
	case errors.Is(err, nerrors.ErrMasterIdentityMissing):
		h.logger.Debug("relay master identity not loaded; the card says so", "error", err)
	default:
		h.logger.Warn("relay master fingerprint unavailable; the card says so", "error", err)
	}
	return ""
}

// rows lists the registered nodes and, when probe is set, joins each with its probe by node id. A node without a
// probe has an empty state.
func (h *Handlers) rows(ctx context.Context, probe bool) ([]state.Row, error) {
	nodes, err := h.uc.List.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the relay nodes: %w", err)
	}
	// A failed probe pass leaves the nodes unchecked rather than failing the whole card: the list still shows every node.
	var statuses []models.Status
	if probe {
		if checked, checkErr := h.uc.Check.Execute(ctx); checkErr == nil {
			statuses = checked
		} else {
			h.logger.Warn("relay node probe pass failed; the nodes are listed without their state", "error", checkErr)
		}
	}
	byID := make(map[string]models.Status, len(statuses))
	for _, status := range statuses {
		byID[status.NodeID] = status
	}
	rows := make([]state.Row, 0, len(nodes))
	for _, node := range nodes {
		status := byID[node.ID()]
		rows = append(rows, state.Row{
			ID:          node.ID(),
			Name:        node.Name(),
			Address:     node.Address(),
			Fingerprint: node.Fingerprint(),
			Enabled:     node.Enabled(),
			State:       string(status.State),
			Detail:      status.Detail,
		})
	}
	return rows, nil
}

// logStorageFailure records an action that failed in storage at Error. A validation error is the user's input, not a
// failure of the registry, so only the storage failure key is logged.
func (h *Handlers) logStorageFailure(action string, key state.ErrorKey, err error) {
	if key == state.ErrFailed {
		h.logger.Error("relay node action failed", "action", action, "error", err)
	}
}

// actionErrorKey maps the failure of remove or revoke. A node that is already gone is not a failure: the card shows
// the registry as it is now.
func actionErrorKey(err error) state.ErrorKey {
	if err == nil || errors.Is(err, nerrors.ErrNotFound) {
		return state.ErrNone
	}
	return state.ErrFailed
}

// addErrorKey maps the failure of the add use case to the message of the form.
func addErrorKey(err error) state.ErrorKey {
	switch {
	case errors.Is(err, nerrors.ErrInvalidName):
		return state.ErrInvalidName
	case errors.Is(err, nerrors.ErrInvalidAddress):
		return state.ErrInvalidAddress
	case errors.Is(err, nerrors.ErrInvalidFingerprint):
		return state.ErrInvalidFingerprint
	case errors.Is(err, nerrors.ErrDuplicate):
		return state.ErrDuplicate
	default:
		return state.ErrFailed
	}
}
