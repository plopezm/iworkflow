package bots_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

type localState outbound.LocalSearchStatus

func (s localState) Status() outbound.LocalSearchStatus { return outbound.LocalSearchStatus(s) }

// With no saved provider the managed instance answers on its loopback address; a saved provider takes precedence.
func TestSearchUsesTheManagedInstanceUntilAProviderIsSaved(t *testing.T) {
	ctx := context.Background()
	instance := func(title string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"results":[{"title":"`+title+`","url":"https://example.com","content":"c"}]}`)
		}))
		t.Cleanup(server.Close)
		return server
	}
	managed, saved := instance("managed"), instance("saved")
	web := persistence.NewWebSettings(dbtest.New(t))
	search := tools.NewStoredSearch(web).WithLocal(localState{Phase: outbound.LocalSearchRunning, URL: managed.URL})

	results, err := search.Search(ctx, "go", 3)
	require.NoError(t, err)
	assert.Equal(t, "managed", results[0].Title)

	require.NoError(t, web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "searxng", BaseURL: saved.URL}))
	results, err = search.Search(ctx, "go", 3)
	require.NoError(t, err)
	assert.Equal(t, "saved", results[0].Title)
}

func TestSearchSaysWhyTheManagedInstanceCannotAnswer(t *testing.T) {
	web := persistence.NewWebSettings(dbtest.New(t))
	cases := map[outbound.LocalSearchPhase]string{
		outbound.LocalSearchOff:        "the local search is not running yet: it starts a few seconds after a bot needs it",
		outbound.LocalSearchInstalling: "try again in a few minutes",
		outbound.LocalSearchStarting:   "try again in a few minutes",
		outbound.LocalSearchFailed:     "the local search failed (no network)",
		outbound.LocalSearchNotEnabled: "the local search is not enabled",
		outbound.LocalSearchDisabled:   "a provider must be chosen",
	}
	for phase, want := range cases {
		search := tools.NewStoredSearch(web).WithLocal(localState{Phase: phase, Detail: "no network"})
		_, err := search.Search(context.Background(), "go", 3)
		require.ErrorContains(t, err, want, string(phase))
	}
}
