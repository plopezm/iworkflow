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

// KnowledgeScreen is the sources card of one bot: one row per source. The sources the bot keeps are the truth, and the latest ingest of
// a source gives its row its state: in progress, done with its warnings, or failed with its reason. A source the bot keeps with no
// ingest is listed plainly; a source its latest ingest finished but that the bot no longer keeps is not listed. A failure to list the
// sources is shown and keeps the ingests.
func (h *Handlers) KnowledgeScreen(ctx context.Context, botID string) state.KnowledgeSourcesScreen {
	screen := state.KnowledgeSourcesScreen{BotID: botID}
	var jobs []application.KnowledgeJob
	if h.uc.KnowledgeJobs != nil {
		jobs = h.uc.KnowledgeJobs.ForBot(botID)
	}
	// latest is the position of the last ingest of each source, in the order the ingests started.
	latest := make(map[string]int, len(jobs))
	for i, job := range jobs {
		latest[sourceLabel(string(job.Kind), job.Locator)] = i
	}
	kept := map[string]bool{}
	if h.uc.ListKnowledge != nil {
		sources, err := h.uc.ListKnowledge.Execute(ctx, botID)
		if err != nil {
			screen.Failure = firstFailure(screen.Failure, err)
		}
		for _, source := range sources {
			label := source.Label()
			kept[label] = true
			if _, ingested := latest[label]; ingested {
				continue // the latest ingest of this source is its row
			}
			screen.Sources = append(screen.Sources, state.KnowledgeSourceRow{Kind: string(source.Kind()), Locator: source.Locator()})
		}
	}
	for i, job := range jobs {
		label := sourceLabel(string(job.Kind), job.Locator)
		if latest[label] != i {
			continue // only the latest ingest of a source has a row
		}
		switch {
		case job.State == application.KnowledgeRunning, job.State == application.KnowledgeFailed:
		case kept[label]:
		default:
			continue // done, and no longer kept: removed by the bot
		}
		screen.Jobs = append(screen.Jobs, state.KnowledgeJobRow{
			Kind: string(job.Kind), Locator: job.Locator, State: knowledgeJobStatus(job.State),
			Notes: knowledgeNotes(job.Notes), Failure: state.KnowledgeFailure(job.Failure),
		})
	}
	return screen
}

// sourceLabel is the label that names a source: its kind and its locator, as the source's own label does.
func sourceLabel(kind string, locator string) string {
	return fmt.Sprintf("%s: %s", kind, locator)
}

// knowledgeNotes copies the warnings of an ingest to the card: the codes are the same, so the card words them itself.
func knowledgeNotes(notes []application.KnowledgeNote) []state.KnowledgeNote {
	out := make([]state.KnowledgeNote, 0, len(notes))
	for _, note := range notes {
		out = append(out, state.KnowledgeNote{Code: state.KnowledgeNoteCode(note.Code), Count: note.Count, Limit: note.Limit, Root: note.Root})
	}
	return out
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
