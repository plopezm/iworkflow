package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
)

// nodeAgentsStub names the programs of the agents that run on a node: an agent that is not in it cannot.
type nodeAgentsStub map[string]string

func (s nodeAgentsStub) RunsOnNode(runtime models.RuntimeID) bool {
	_, ok := s[runtime.String()]
	return ok
}

func (s nodeAgentsStub) NodeProgram(runtime models.RuntimeID) (string, bool) {
	program, ok := s[runtime.String()]
	return program, ok
}

// nodeProgramsStub is the node's answer about its programs, or the error asking it met.
type nodeProgramsStub struct {
	set outbound.NodeProgramSet
	err error
}

func (s nodeProgramsStub) Programs(context.Context, string) (outbound.NodeProgramSet, error) {
	return s.set, s.err
}

// agentSectionOffers serves the agent section of the create page for node and returns its page.
func agentSectionOffers(t *testing.T, runtimes []string, node string, nodes *application.NodeRuntimes) string {
	t.Helper()
	workspaces := sidebarWorkspaces{refs: []models.WorkspaceRef{{ID: "w1", Name: "api", Path: "/repos/api"}}}
	lifecycle := application.NewTaskLifecycle(lazyTasks{}, nil, lazyWorkspaceFinder{workspaces}, time.Now)
	uc := httpinbound.BoardUseCases{
		Get:          application.NewGetTask(lifecycle),
		Workspaces:   workspaces,
		AgentCatalog: lazyCatalog{info: outbound.AgentCatalogInfo{Runtimes: runtimes}},
		NodeRuntimes: nodes,
	}
	router := chi.NewRouter()
	httpinbound.NewBoardHandlers(uc, time.Now).Mount(router)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	target := "/board/tasks/agent-section?scope=abc123"
	if node != "" {
		target += "&node_id=" + node
	}
	req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

// The agent list of a chosen node holds only the agents the node can run: the form does not offer pi on a node that has no
// pi program.
func TestAgentSectionOffersOnlyTheAgentsTheChosenNodeRuns(t *testing.T) {
	t.Parallel()
	nodes := application.NewNodeRuntimes(nodeAgentsStub{"claude": "claude", "pi": "pi"},
		nodeProgramsStub{set: outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}})

	html := agentSectionOffers(t, []string{"pi", "claude"}, "node-ana", nodes)

	assert.Contains(t, html, `value="claude"`)
	assert.NotContains(t, html, `value="pi"`, "a runtime the node cannot run is not offered")
}

// Without a node the form offers every runtime of the catalog, as before.
func TestAgentSectionOffersEveryRuntimeWhenNoNodeIsChosen(t *testing.T) {
	t.Parallel()
	nodes := application.NewNodeRuntimes(nodeAgentsStub{"claude": "claude"}, nodeProgramsStub{})

	html := agentSectionOffers(t, []string{"pi", "claude"}, "", nodes)

	assert.Contains(t, html, `value="pi"`)
	assert.Contains(t, html, `value="claude"`)
}

// A chosen node that cannot be asked offers no agent: the form shows none for it rather than all of them.
func TestAgentSectionOffersNothingForANodeThatCannotBeAsked(t *testing.T) {
	t.Parallel()
	nodes := application.NewNodeRuntimes(nodeAgentsStub{"claude": "claude"}, nodeProgramsStub{err: errors.New("node offline")})

	html := agentSectionOffers(t, []string{"claude"}, "node-ana", nodes)

	assert.NotContains(t, html, `value="claude"`)
}
