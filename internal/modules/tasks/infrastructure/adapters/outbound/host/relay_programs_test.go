package host

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// Only a 404 on the capability route means the node predates it; any other refusal is a failure of the probe, so the start
// is not trusted to a node it could not ask.
func TestMissingRouteIsTheNotFoundAnswerOnly(t *testing.T) {
	t.Parallel()
	notFound := &relayproto.RemoteError{Status: http.StatusNotFound, Code: relayproto.CodeInternal}
	conflict := &relayproto.RemoteError{Status: http.StatusConflict, Code: relayproto.CodeInternal}

	assert.True(t, isMissingRoute(notFound))
	assert.True(t, isMissingRoute(fmt.Errorf("relay request: %w", notFound)))
	assert.False(t, isMissingRoute(conflict))
	assert.False(t, isMissingRoute(fmt.Errorf("connection reset")))
}

// The available list names the programs the node runs, in its order, and nothing else.
func TestAvailableProgramsNamesWhatTheNodeRuns(t *testing.T) {
	t.Parallel()
	answer := relayproto.AgentProgramsResult{Programs: []relayproto.AgentProgram{
		{Name: "claude", Available: true},
		{Name: "pi", Available: false},
		{Name: "gentle-shell", Available: true},
	}}

	assert.Equal(t, []string{"claude", "gentle-shell"}, availablePrograms(answer))
}

// An answer is reused for the same node at the same endpoint, and never for another node or after the endpoint changed.
func TestProgramCacheReusesTheAnswerOnlyForTheSameEndpoint(t *testing.T) {
	t.Parallel()
	cache := newProgramCache()
	set := outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}
	cache.put("node-ana", "10.0.0.2:9443|aa", set)

	got, ok := cache.get("node-ana", "10.0.0.2:9443|aa")
	require.True(t, ok)
	assert.Equal(t, set, got)

	_, ok = cache.get("node-ana", "10.0.0.9:9443|aa")
	assert.False(t, ok, "a node that moved is asked again")
	_, ok = cache.get("node-bob", "10.0.0.2:9443|aa")
	assert.False(t, ok, "another node is never answered with this one")
}
