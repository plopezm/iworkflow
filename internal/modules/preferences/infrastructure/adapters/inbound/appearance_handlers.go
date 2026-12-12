package inbound

import (
	"encoding/json"
	"errors"
	"net/http"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound/dto"
)

// saveAppearance stores the whole look the browser sends and answers with the stored one. An invalid theme is a
// request error (400); a storage failure is logged and answered with 500, and the browser keeps its values.
func (h *Handlers) saveAppearance(w http.ResponseWriter, r *http.Request) {
	input, err := dto.DecodeAppearance(w, r)
	if err != nil {
		if errors.Is(err, dto.ErrBodyTooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		badRequest(w, err)
		return
	}
	look, saveErr := h.useCases.SaveAppearance.Execute(r.Context(), input)
	if saveErr != nil {
		h.appearanceError(w, saveErr)
		return
	}
	h.writeAppearance(w, look)
}

// resetAppearance restores the defaults on the server and answers with them, so the browser applies the same look.
func (h *Handlers) resetAppearance(w http.ResponseWriter, r *http.Request) {
	look, err := h.useCases.ResetAppearance.Execute(r.Context())
	if err != nil {
		h.appearanceError(w, err)
		return
	}
	h.writeAppearance(w, look)
}

func (h *Handlers) appearanceError(w http.ResponseWriter, err error) {
	var invalid *domainerrors.InvalidThemeError
	if errors.As(err, &invalid) {
		badRequest(w, err)
		return
	}
	h.logger.Error("could not save the appearance", "error", err)
	http.Error(w, "could not save the appearance", http.StatusInternalServerError)
}

func (h *Handlers) writeAppearance(w http.ResponseWriter, look models.Appearance) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(dto.FromAppearance(look)); err != nil {
		h.logger.Warn("could not write the appearance answer", "error", err)
	}
}
