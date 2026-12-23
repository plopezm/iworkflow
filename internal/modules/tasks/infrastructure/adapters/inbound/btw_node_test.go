package inbound

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The btw entry, the thread and the composer are hidden for a task that runs on an irelay node, even when its runtime
// answers btw questions: the use case refuses them there, so the page offers none.
func TestBtwIsHiddenForATaskOnANode(t *testing.T) {
	t.Parallel()
	capable := &capabilitiesFake{btw: true}
	handlers := &DetailHandlers{uc: DetailUseCases{Capabilities: capable}}
	local := btwDetailTask(t)
	node := btwDetailTask(t)
	node.NodeID = "node-1"

	assert.True(t, handlers.canBtw(local), "a local task keeps the btw entry")
	assert.True(t, handlers.btwListCanOffer(local), "a local task keeps the btw list")
	assert.False(t, handlers.canBtw(node), "a task on a node offers no btw")
	assert.False(t, handlers.btwListCanOffer(node), "a task on a node offers no btw list")
}
