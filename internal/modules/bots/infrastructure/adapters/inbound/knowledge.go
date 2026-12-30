//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountKnowledge registers the sources card of the knowledge tab. Its answer is the card alone, so a refresh leaves the picker that
// sits beside it open.
//
//	GET /bots/bot/{id}/knowledge/sources   the sources card, with the background ingests and their progress
func (h *Handlers) mountKnowledge(r chi.Router) {
	r.Get("/bots/bot/{id}/knowledge/sources", h.knowledgeSourcesRoute)
}

// KnowledgeSourcesPage is the sources of the knowledge tab of one bot: the card and the picker that adds a source from the server.
func (h *Handlers) KnowledgeSourcesPage(ctx context.Context, botID string) templ.Component {
	return components.KnowledgeSourcesSection(h.KnowledgeScreen(ctx, botID), h.KnowledgeTarget(botID))
}

// KnowledgeTarget is the picker that adds a file or a folder of the server as a source of one bot.
func (h *Handlers) KnowledgeTarget(botID string) folderpicker.Target {
	return components.KnowledgePickerTarget(botID, func(ctx context.Context) state.KnowledgeSourcesScreen {
		return h.KnowledgeScreen(ctx, botID)
	})
}

// KnowledgeScreen is the sources card of one bot: the background ingests of this run, and the sources the bot keeps that no
// ingest of this run names. A failure to list the sources is shown and keeps the ingests.
func (h *Handlers) KnowledgeScreen(ctx context.Context, botID string) state.KnowledgeSourcesScreen {
	screen := state.KnowledgeSourcesScreen{BotID: botID}
	named := map[string]bool{}
	if h.uc.KnowledgeJobs != nil {
		for _, job := range h.uc.KnowledgeJobs.ForBot(botID) {
			label := fmt.Sprintf("%s: %s", job.Kind, job.Locator)
			named[label] = true
			screen.Jobs = append(screen.Jobs, state.KnowledgeJobRow{
				Kind: string(job.Kind), Locator: job.Locator, State: knowledgeJobStatus(job.State), Notes: job.Notes, Err: job.Err,
			})
		}
	}
	if h.uc.ListKnowledge == nil {
		return screen
	}
	sources, err := h.uc.ListKnowledge.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	for _, source := range sources {
		if !named[source.Label()] {
			screen.Sources = append(screen.Sources, state.KnowledgeSourceRow{Kind: string(source.Kind()), Locator: source.Locator()})
		}
	}
	return screen
}

// knowledgeJobStatus is the card's status of an ingest.
func knowledgeJobStatus(status application.KnowledgeJobState) state.KnowledgeJobStatus {
	switch status {
	case application.KnowledgeDone:
		return state.KnowledgeJobDone
	case application.KnowledgeFailed:
		return state.KnowledgeJobFailed
	}
	return state.KnowledgeJobRunning
}

// knowledgeSourcesRoute answers the sources card of a bot.
func (h *Handlers) knowledgeSourcesRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.KnowledgeSourcesCard(h.KnowledgeScreen(r.Context(), botID), h.KnowledgeTarget(botID), false))
}
