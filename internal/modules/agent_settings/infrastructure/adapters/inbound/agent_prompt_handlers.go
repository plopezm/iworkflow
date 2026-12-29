package inbound

import (
	"context"
	"log/slog"
	"net/http"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/agent_settings/application"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/agent_settings/presentation/components"
)

// WithAgentPrompt enables the first-run agent prompt. isChosen tells whether an agent is stored, choose stores the agent
// picked in the prompt, and logger reports the reads that fail. The returned handlers mount the prompt routes.
func (h *Handlers) WithAgentPrompt(logger *slog.Logger, isChosen *application.IsAgentChosen, choose *application.ChooseAgent) *Handlers {
	if logger == nil {
		logger = slog.Default()
	}
	h.logger = logger
	h.isAgentChosen = isChosen
	h.chooseAgent = choose
	return h
}

// showAgentPrompt answers the first-run agent prompt. It is shown once the language was chosen, while no agent is stored
// and at least one agent is installed. Otherwise the body is empty, which removes the placeholder that asked for it. A
// failed read is logged and shows nothing: asking again a user who may have chosen could overwrite the choice.
func (h *Handlers) showAgentPrompt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !i18n.StateFrom(ctx).Chosen {
		emptyAnswer(w)
		return
	}
	chosen, err := h.isAgentChosen.Execute(ctx)
	if err != nil {
		h.logger.Warn("could not read whether the agent was chosen", "error", err)
		emptyAnswer(w)
		return
	}
	if chosen {
		emptyAnswer(w)
		return
	}
	runtimes := dto.RuntimeIDs(h.listRuntimes.Execute(ctx))
	if len(runtimes) == 0 {
		// Nothing can be picked here; the launch error already says so.
		emptyAnswer(w)
		return
	}
	web.Render(w, r, http.StatusOK, components.AgentPrompt(runtimes, "")) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// chooseAgentPrompt stores the agent picked in the dialog. The first answer is the one kept: when an agent is stored
// already (another tab, or the selector), the dialog just closes. A refused choice (unknown, not installed, or a storage
// failure) stays in the dialog with its reason, and nothing is stored. A closed dialog sends the chosen event, so the
// mode prompt asks for its dialog without a reload.
func (h *Handlers) chooseAgentPrompt(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if err := h.chooseFirstAgent(r.Context(), r.PostForm.Get("runtime")); err != nil {
		h.renderAgentPrompt(w, r, err.Error())
		return
	}
	web.Trigger(w, components.AgentPromptChosenEvent)
	emptyAnswer(w)
}

// chooseFirstAgent stores the agent under the same lock as the bar changes: each of those writes the whole settings row
// from a read, so an agent stored between that read and its write would otherwise be lost.
func (h *Handlers) chooseFirstAgent(ctx context.Context, raw string) error {
	h.changeMu.Lock()
	defer h.changeMu.Unlock()
	_, err := h.chooseAgent.Execute(ctx, raw)
	return err //nolint:wrapcheck // the reason is shown in the dialog as it is
}

// renderAgentPrompt answers with the dialog and the reason the choice was refused.
func (h *Handlers) renderAgentPrompt(w http.ResponseWriter, r *http.Request, reason string) {
	runtimes := dto.RuntimeIDs(h.listRuntimes.Execute(r.Context()))
	web.Render(w, r, http.StatusOK, components.AgentPrompt(runtimes, reason)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// emptyAnswer answers 200 with no body: the placeholder or the dialog swaps itself out with outerHTML.
func emptyAnswer(w http.ResponseWriter) {
	w.WriteHeader(http.StatusOK)
}
