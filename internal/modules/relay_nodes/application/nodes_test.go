package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
)

func TestAddNodeStoresAnEnabledNodeWithNormalizedFingerprint(t *testing.T) {
	repo := &memoryRepo{}
	add := NewAddNode(repo, &sequenceIDs{}, fixedClock{})

	node, err := add.Execute(context.Background(), AddNodeInput{
		Name: " build box ", Address: "10.0.0.5:9443",
		Fingerprint: "01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF",
	})

	require.NoError(t, err)
	assert.Equal(t, "node-1", node.ID())
	assert.Equal(t, "build box", node.Name())
	assert.Equal(t, goodFingerprint, node.Fingerprint())
	assert.True(t, node.Enabled())
	assert.Equal(t, testNow, node.CreatedAt())
	assert.Len(t, repo.nodes, 1)
}

func TestAddNodeRejectsInvalidInputWithoutStoringAnything(t *testing.T) {
	cases := []struct {
		name  string
		input AddNodeInput
		want  error
	}{
		{"empty name", AddNodeInput{Name: " ", Address: "h:1", Fingerprint: goodFingerprint}, nerrors.ErrInvalidName},
		{"no port", AddNodeInput{Name: "a", Address: "host", Fingerprint: goodFingerprint}, nerrors.ErrInvalidAddress},
		{"port zero", AddNodeInput{Name: "a", Address: "host:0", Fingerprint: goodFingerprint}, nerrors.ErrInvalidAddress},
		{"port too big", AddNodeInput{Name: "a", Address: "host:70000", Fingerprint: goodFingerprint}, nerrors.ErrInvalidAddress},
		{"url instead of address", AddNodeInput{Name: "a", Address: "https://host:9", Fingerprint: goodFingerprint}, nerrors.ErrInvalidAddress},
		{"short fingerprint", AddNodeInput{Name: "a", Address: "h:1", Fingerprint: "abc"}, nerrors.ErrInvalidFingerprint},
		{"non hex fingerprint", AddNodeInput{Name: "a", Address: "h:1", Fingerprint: "zz" + goodFingerprint[2:]}, nerrors.ErrInvalidFingerprint},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &memoryRepo{}
			_, err := NewAddNode(repo, &sequenceIDs{}, fixedClock{}).Execute(context.Background(), tc.input)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, repo.nodes)
		})
	}
}

func TestAddNodeReportsADuplicateAndKeepsTheFirstNode(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "box", "10.0.0.5:9443", true)}}

	_, err := NewAddNode(repo, &sequenceIDs{}, fixedClock{}).Execute(context.Background(),
		AddNodeInput{Name: "other", Address: "10.0.0.5:9443", Fingerprint: goodFingerprint})

	assert.ErrorIs(t, err, nerrors.ErrDuplicate)
	assert.Len(t, repo.nodes, 1)
}

func TestListNodesReturnsTheStoredNodes(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "a", "h:1", true), mustNode("n2", "b", "h:2", false)}}

	nodes, err := NewListNodes(repo).Execute(context.Background())

	require.NoError(t, err)
	assert.Len(t, nodes, 2)
}

func TestRemoveNodeDeletesItAndReportsAMissingOne(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "a", "h:1", true)}}
	remove := NewRemoveNode(repo)

	require.NoError(t, remove.Execute(context.Background(), "n1"))
	assert.Empty(t, repo.nodes)
	assert.ErrorIs(t, remove.Execute(context.Background(), "n1"), nerrors.ErrNotFound)
}

func TestSetNodeEnabledRevokesAndRestoresANode(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "a", "h:1", true)}}
	set := NewSetNodeEnabled(repo)

	require.NoError(t, set.Execute(context.Background(), "n1", false))
	assert.False(t, repo.nodes[0].Enabled())
	require.NoError(t, set.Execute(context.Background(), "n1", true))
	assert.True(t, repo.nodes[0].Enabled())
	assert.ErrorIs(t, set.Execute(context.Background(), "missing", true), nerrors.ErrNotFound)
}

func TestCheckNodesNeverProbesARevokedNode(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "a", "h:1", true), mustNode("n2", "b", "h:2", false)}}
	probe := &scriptedProbe{answers: map[string]models.State{"n1": models.StateOnline}}

	statuses, err := NewCheckNodes(repo, probe, time.Second).Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []models.Status{
		{NodeID: "n1", State: models.StateOnline},
		{NodeID: "n2", State: models.StateRevoked},
	}, statuses)
	assert.Equal(t, []string{"n1"}, probe.probed)
}

func TestCheckNodesKeepsRegistryOrderAndReportsEveryState(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{
		mustNode("n1", "a", "h:1", true), mustNode("n2", "b", "h:2", true), mustNode("n3", "c", "h:3", true),
	}}
	probe := &scriptedProbe{answers: map[string]models.State{
		"n1": models.StateUntrusted, "n2": models.StateIncompatible, "n3": models.StateOffline,
	}}

	statuses, err := NewCheckNodes(repo, probe, time.Second).Execute(context.Background())

	require.NoError(t, err)
	require.Len(t, statuses, 3)
	assert.Equal(t, models.StateUntrusted, statuses[0].State)
	assert.Equal(t, models.StateIncompatible, statuses[1].State)
	assert.Equal(t, models.StateOffline, statuses[2].State)
}

func TestCheckNodesBoundsASlowNodeWithTheTimeout(t *testing.T) {
	repo := &memoryRepo{nodes: []models.Node{mustNode("n1", "a", "h:1", true)}}
	probe := &scriptedProbe{block: make(chan struct{})}

	statuses, err := NewCheckNodes(repo, probe, 20*time.Millisecond).Execute(context.Background())

	require.NoError(t, err)
	require.Len(t, statuses, 1)
	assert.Equal(t, models.StateOffline, statuses[0].State)
}

func TestCheckNodesPropagatesARepositoryFailure(t *testing.T) {
	repo := &memoryRepo{err: errors.New("disk")}

	_, err := NewCheckNodes(repo, &scriptedProbe{}, time.Second).Execute(context.Background())

	assert.Error(t, err)
}
