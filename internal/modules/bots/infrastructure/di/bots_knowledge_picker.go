package di

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/presentation/components"
)

// WithLifetime gives the background ingests of the knowledge sources the context they run on. The app passes its own, so they end
// with it; Module.CloseKnowledge waits for them. Without it they run on a background context, as in tests.
func WithLifetime(ctx context.Context) ModuleOption {
	return func(s *moduleSettings) { s.lifetime = ctx }
}

// knowledgeLifetime is the context of the background ingests: the one given, or a background context when none was.
func knowledgeLifetime(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// CloseKnowledge cancels the background ingests of the knowledge sources and waits until they have ended. The app calls it on
// shutdown, before it releases what the jobs use.
func (m *Module) CloseKnowledge() {
	if m != nil && m.knowledgeJobs != nil {
		m.knowledgeJobs.Close()
	}
}

// mountKnowledgePicker registers the picker that adds a file or a folder of the server as a source of a bot. The picker is built for
// the bot of each request, so its routes and its judging of a choice are the bot's own.
//
//	GET|POST /bots/bot/{id}/knowledge/picker[/...]   the picker: open, entries, select, create
func (m *Module) mountKnowledgePicker(r chi.Router) {
	if m.knowledgeJobs == nil || m.serverBrowser.List == nil || m.serverBrowser.Create == nil {
		return
	}
	picker := http.HandlerFunc(m.serveKnowledgePicker)
	r.Handle("/bots/bot/{id}/knowledge/picker", picker)
	r.Handle("/bots/bot/{id}/knowledge/picker/*", picker)
}

// serveKnowledgePicker answers one request of the knowledge picker of the bot named in its path.
func (m *Module) serveKnowledgePicker(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	inner := chi.NewRouter()
	folderpicker.New(m.handlers.KnowledgeTarget(botID), m.knowledgeBrowser(botID)).Mount(inner)
	inner.ServeHTTP(w, r)
}

// knowledgeBrowser lists the folders of the server like the other pickers, and the files of a folder too. A choice starts the
// source's ingest in the background: the runner judges the path with the knowledge reach first, so a path outside the bot's
// directory and its workspaces is refused with its reason, and nothing starts.
func (m *Module) knowledgeBrowser(botID string) folderpicker.Browser {
	server := m.serverBrowser
	return folderpicker.Browser{
		List: func(ctx context.Context, path string) (folderpicker.Listing, error) {
			listing, err := server.List(ctx, path)
			if err != nil {
				return folderpicker.Listing{}, err //nolint:wrapcheck // the domain error text is user-visible and must stay identical.
			}
			files, err := listFiles(listing.Path)
			if err != nil {
				return folderpicker.Listing{}, err
			}
			listing.Entries = append(listing.Entries, files...)
			return listing, nil
		},
		Create: server.Create,
		Check:  m.botFolderCheck,
		Choose: func(ctx context.Context, path string) error {
			_, _, err := m.knowledgeJobs.Start(ctx, botID, path)
			if err == nil {
				return nil
			}
			// The refusal keeps its log text; the picker shows the reason of its code in the language of the request.
			code := string(application.KnowledgeFailureOf(err))
			return folderpicker.Refusal{English: err.Error(), Words: func(ctx context.Context) string {
				return components.KnowledgeFailureWords(ctx, code)
			}}
		},
	}
}

// listFiles lists the regular files of a folder, in name order. The protection of a file is judged when it is chosen, not here.
func listFiles(dir string) ([]folderpicker.Entry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err //nolint:wrapcheck // the listing error is shown in the picker as it is.
	}
	files := make([]folderpicker.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			files = append(files, folderpicker.Entry{Name: entry.Name(), Path: filepath.Join(dir, entry.Name()), IsFile: true})
		}
	}
	return files, nil
}
