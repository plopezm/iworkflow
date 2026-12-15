package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/restart"
	summariespages "iworkflow/internal/modules/summaries/presentation/pages"
	summariesstate "iworkflow/internal/modules/summaries/presentation/state"
)

// composeSummariesApp composes the whole server over a migrated temporary database, without starting it.
func composeSummariesApp(t *testing.T) *App {
	t.Helper()
	application, err := New(context.Background(), Deps{
		DB:        dbtest.New(t),
		Config:    NewTestConfig(t),
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		StaticDir: t.TempDir(),
		Listen:    listen.Info{Addr: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 3000)},
		Restart:   restart.NewHandle(),
	})
	require.NoError(t, err)
	return application
}

// The files of the summaries screen are served by the summaries module behind the same router as the others. With
// no summary generated yet the list says so.
func TestSummariesFilesRouteListsNoSummariesYet(t *testing.T) {
	t.Parallel()
	router := composeSummariesApp(t).Router()

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, summariesstate.FilesPath, nil))

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "No summaries generated yet.")
}

// The summaries screen is a top-level destination of the sidebar, right after Jira.
func TestSummariesNavEntryIsListedAfterJira(t *testing.T) {
	t.Parallel()
	index := -1
	for position, entry := range navEntries {
		if entry.Href == summariesstate.PagePath {
			index = position
		}
	}
	require.NotEqual(t, -1, index, "the nav entry of /summaries is missing")
	require.Positive(t, index)
	assert.Equal(t, jiraPath, navEntries[index-1].Href)
	assert.Equal(t, summariespages.Title(context.Background()), navEntries[index].Title(context.Background()))
}

// A running generation is stopped before the agents, since it runs them.
func TestSummaryGenerationStopsBeforeTheAgents(t *testing.T) {
	t.Parallel()
	steps := composeSummariesApp(t).shutdownSteps()
	position := func(name string) int {
		for index, step := range steps {
			if step.name == name {
				return index
			}
		}
		return -1
	}

	generation := position("stop the summary generation")
	agents := position("stop the agents")
	require.NotEqual(t, -1, generation, "the summary generation shutdown step is missing")
	require.NotEqual(t, -1, agents)
	assert.Less(t, generation, agents)
}

// The key points captures started by the finishes are stopped with the summary generation, before the agents.
func TestSummaryGenerationStopsTheKeyPointsCaptures(t *testing.T) {
	t.Parallel()
	application := composeSummariesApp(t)
	var generation shutdownStep
	for _, step := range application.shutdownSteps() {
		if step.name == "stop the summary generation" {
			generation = step
		}
	}
	require.NotNil(t, generation.run, "the summary generation shutdown step is missing")

	require.NoError(t, generation.run(context.Background()))

	assert.Error(t, application.summariesCapture.ctx.Err(), "the captures must be cancelled")
}
