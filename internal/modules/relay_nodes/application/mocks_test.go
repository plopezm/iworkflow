package application

import (
	"context"
	"fmt"
	"sync"
	"time"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
)

const goodFingerprint string = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

var testNow time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

type memoryRepo struct {
	mu    sync.Mutex
	nodes []models.Node
	err   error
}

func (r *memoryRepo) List(context.Context) ([]models.Node, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]models.Node(nil), r.nodes...), r.err
}

func (r *memoryRepo) Get(_ context.Context, id string) (models.Node, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.nodes {
		if n.ID() == id {
			return n, nil
		}
	}
	return models.Node{}, nerrors.ErrNotFound
}

func (r *memoryRepo) Save(_ context.Context, node models.Node) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	for _, n := range r.nodes {
		if n.Name() == node.Name() || n.Address() == node.Address() {
			return nerrors.ErrDuplicate
		}
	}
	r.nodes = append(r.nodes, node)
	return nil
}

func (r *memoryRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, n := range r.nodes {
		if n.ID() == id {
			r.nodes = append(r.nodes[:i], r.nodes[i+1:]...)
			return nil
		}
	}
	return nerrors.ErrNotFound
}

func (r *memoryRepo) SetEnabled(_ context.Context, id string, enabled bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, n := range r.nodes {
		if n.ID() == id {
			updated, err := models.NewNode(n.ID(), n.Name(), n.Address(), n.Fingerprint(), enabled, n.CreatedAt())
			if err != nil {
				return err
			}
			r.nodes[i] = updated
			return nil
		}
	}
	return nerrors.ErrNotFound
}

type sequenceIDs struct{ n int }

func (s *sequenceIDs) NewID() string {
	s.n++
	return fmt.Sprintf("node-%d", s.n)
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return testNow }

// scriptedProbe answers per node ID and records which nodes were probed.
type scriptedProbe struct {
	mu      sync.Mutex
	answers map[string]models.State
	probed  []string
	block   chan struct{}
}

func (p *scriptedProbe) Probe(ctx context.Context, node models.Node) models.Status {
	p.mu.Lock()
	p.probed = append(p.probed, node.ID())
	state, ok := p.answers[node.ID()]
	block := p.block
	p.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return models.Status{NodeID: node.ID(), State: models.StateOffline, Detail: ctx.Err().Error()}
		}
	}
	if !ok {
		state = models.StateOnline
	}
	return models.Status{NodeID: node.ID(), State: state}
}

func mustNode(id string, name string, address string, enabled bool) models.Node {
	node, err := models.NewNode(id, name, address, goodFingerprint, enabled, testNow)
	if err != nil {
		panic(err)
	}
	return node
}
