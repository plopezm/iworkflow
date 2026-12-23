package host

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// programsTTL is how long an answer about the programs of a node is reused. A start and a form render ask the same node
// again within seconds, and an agent is installed or removed rarely, so a short reuse saves the round trip without hiding
// a change for long.
const programsTTL = 30 * time.Second

// Programs asks the node nodeID which agent programs it can run, over the pinned channel of the node. A node that answers
// 404 to the capability route predates it: its programs are unknown (Known false), not missing. Any other failure is
// werrors.ErrNodeNotReady with the cause, and nothing is cached for it.
func (r *RelayRemote) Programs(ctx context.Context, nodeID string) (outbound.NodeProgramSet, error) {
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return outbound.NodeProgramSet{}, err
	}
	key := endpoint.Address + "|" + endpoint.Fingerprint
	if set, ok := r.programs.get(nodeID, key); ok {
		return set, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	answer, err := relayproto.AgentPrograms(callCtx, client, baseURL(endpoint))
	var set outbound.NodeProgramSet
	switch {
	case err == nil:
		set = outbound.NodeProgramSet{Known: true, Available: availablePrograms(answer)}
	case isMissingRoute(err):
		set = outbound.NodeProgramSet{Known: false}
	default:
		return outbound.NodeProgramSet{}, nodeCallError("consultar los programas del nodo", err)
	}
	r.programs.put(nodeID, key, set)
	return set, nil
}

// isMissingRoute reports whether the node refused the capability route as absent, which is what a node that predates it
// answers.
func isMissingRoute(err error) bool {
	var refused *relayproto.RemoteError
	return errors.As(err, &refused) && refused.Status == http.StatusNotFound
}

// availablePrograms names the programs the node answered it can run.
func availablePrograms(answer relayproto.AgentProgramsResult) []string {
	names := make([]string, 0, len(answer.Programs))
	for _, program := range answer.Programs {
		if program.Available {
			names = append(names, program.Name)
		}
	}
	return names
}

// programCache keeps the last answer of each node for programsTTL. An answer is reused only while the node's address and
// pinned fingerprint are the ones it was asked with.
type programCache struct {
	mu      sync.Mutex
	entries map[string]programEntry
}

type programEntry struct {
	key string
	at  time.Time
	set outbound.NodeProgramSet
}

func newProgramCache() *programCache {
	return &programCache{entries: map[string]programEntry{}}
}

func (c *programCache) get(nodeID string, key string) (outbound.NodeProgramSet, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[nodeID]
	if !ok || entry.key != key || time.Since(entry.at) >= programsTTL {
		return outbound.NodeProgramSet{}, false
	}
	return entry.set, true
}

func (c *programCache) put(nodeID string, key string, set outbound.NodeProgramSet) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[nodeID] = programEntry{key: key, at: time.Now(), set: set}
}
