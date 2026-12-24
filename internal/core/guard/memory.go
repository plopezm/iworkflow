package guard

import (
	"context"
	"fmt"
	"slices"
	"sync"
)

// MemoryStore is an in-memory PermissionStore. It is safe for concurrent use and is meant for tests and for wiring
// before a persistent store exists. Its identifiers and timestamps come from the injected generator and clock.
type MemoryStore struct {
	mu      sync.Mutex
	clock   Clock
	ids     IDGenerator
	grants  []Grant
	pending []PendingRequest
}

// NewMemoryStore builds an empty store. It fails with ErrInvalidConfig when clock or ids is nil.
func NewMemoryStore(clock Clock, ids IDGenerator) (*MemoryStore, error) {
	if clock == nil || ids == nil {
		return nil, fmt.Errorf("%w: memory store needs a clock and an id generator", ErrInvalidConfig)
	}
	return &MemoryStore{clock: clock, ids: ids}, nil
}

// Find implements PermissionStore.
func (s *MemoryStore) Find(_ context.Context, actor string, action Action, target string) (Grant, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best Grant
	found := false
	for _, grant := range s.grants {
		if grant.Actor != actor || grant.Action != action || !Covers(action, grant.Target, target) {
			continue
		}
		if !found || (best.Once && !grant.Once) {
			best = grant
			found = true
		}
	}
	return best, found, nil
}

// Save implements PermissionStore.
func (s *MemoryStore) Save(_ context.Context, grant Grant) error {
	if err := grant.validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.grants {
		if existing.ID == grant.ID {
			return fmt.Errorf("%w: grant %s already exists", ErrInvalidRequest, grant.ID)
		}
	}
	s.grants = append(s.grants, grant)
	return nil
}

// Consume implements PermissionStore. Only one-time grants are removed; a permanent grant is left in place.
func (s *MemoryStore) Consume(_ context.Context, grantID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, grant := range s.grants {
		if grant.ID != grantID {
			continue
		}
		if !grant.Once {
			return false, nil
		}
		s.grants = slices.Delete(s.grants, i, i+1)
		return true, nil
	}
	return false, nil
}

// Pending implements PermissionStore. It returns the most recently created request for the key.
func (s *MemoryStore) Pending(_ context.Context, actor string, action Action, target string) (PendingRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := Request{Actor: actor, Action: action, Target: target}
	for i := len(s.pending) - 1; i >= 0; i-- {
		if sameRequest(s.pending[i].Request, key) {
			return s.pending[i], true, nil
		}
	}
	return PendingRequest{}, false, nil
}

// RequestPermission implements PermissionStore. An open request for the same key is returned instead of a new one.
func (s *MemoryStore) RequestPermission(_ context.Context, req Request) (PendingID, error) {
	if err := req.validate(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pending := range s.pending {
		if pending.Open() && sameRequest(pending.Request, req) {
			return pending.ID, nil
		}
	}
	id := PendingID(s.ids.NewID())
	if id == "" {
		return "", fmt.Errorf("%w: generated pending id is empty", ErrInvalidRequest)
	}
	for _, pending := range s.pending {
		if pending.ID == id {
			return "", fmt.Errorf("%w: pending id %s already exists", ErrInvalidRequest, id)
		}
	}
	s.pruneDecided(req)
	s.pending = append(s.pending, PendingRequest{ID: id, Request: req, CreatedAt: s.clock.Now()})
	return id, nil
}

// maxDecidedPending is how many decided requests the store keeps; open ones are never dropped.
const maxDecidedPending int = 1024

// A decided request that was dropped can no longer be looked up: its id then fails with ErrPendingNotFound instead of
// ErrAlreadyDecided. The user is asked again if the same access is attempted, so dropping never grants anything.
//
// pruneDecided drops the decided requests that req supersedes, and the oldest decided ones past the cap. The caller
// holds the lock.
func (s *MemoryStore) pruneDecided(req Request) {
	decided := 0
	for _, pending := range s.pending {
		if !pending.Open() {
			decided++
		}
	}
	s.pending = slices.DeleteFunc(s.pending, func(pending PendingRequest) bool {
		if pending.Open() {
			return false
		}
		if sameRequest(pending.Request, req) {
			return true
		}
		if decided > maxDecidedPending {
			decided--
			return true
		}
		return false
	})
}

// LookupGrant implements PermissionStore.
func (s *MemoryStore) LookupGrant(_ context.Context, id string) (Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, grant := range s.grants {
		if grant.ID == id {
			return grant, nil
		}
	}
	return Grant{}, ErrGrantNotFound
}

// RevokeGrant implements PermissionStore.
func (s *MemoryStore) RevokeGrant(_ context.Context, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, grant := range s.grants {
		if grant.ID == id {
			s.grants = slices.Delete(s.grants, i, i+1)
			return true, nil
		}
	}
	return false, nil
}

// Lookup implements PermissionStore.
func (s *MemoryStore) Lookup(_ context.Context, id PendingID) (PendingRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pending := range s.pending {
		if pending.ID == id {
			return pending, nil
		}
	}
	return PendingRequest{}, ErrPendingNotFound
}

// Resolve implements PermissionStore. An allow decision also creates the grant, under the same lock.
func (s *MemoryStore) Resolve(_ context.Context, id PendingID, decision Decision, decidedBy string) (PendingRequest, error) {
	if !decision.valid() {
		return PendingRequest{}, fmt.Errorf("%w: unknown decision %q", ErrInvalidRequest, decision)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := -1
	for i := range s.pending {
		if s.pending[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return PendingRequest{}, ErrPendingNotFound
	}
	pending := &s.pending[index]
	if !pending.Open() {
		return PendingRequest{}, ErrAlreadyDecided
	}
	now := s.clock.Now()
	// The grant is built and validated before the request is marked decided, so a failure here leaves the request
	// open and the user's answer can be given again.
	var grant Grant
	if decision.allows() {
		grant = Grant{
			ID:        s.ids.NewID(),
			Actor:     pending.Request.Actor,
			Action:    pending.Request.Action,
			Target:    GrantTargetFor(pending.Request.Action, decision, pending.Request.Target),
			Once:      decision == DecisionAllowOnce,
			DecidedBy: decidedBy,
			CreatedAt: now,
		}
		if err := grant.validate(); err != nil {
			return PendingRequest{}, fmt.Errorf("create grant from decision: %w", err)
		}
		s.grants = append(s.grants, grant)
	}
	pending.Decision = decision
	pending.DecidedBy = decidedBy
	pending.DecidedAt = now
	return *pending, nil
}

// MemoryAuditor is an in-memory Auditor for tests. It is safe for concurrent use.
type MemoryAuditor struct {
	mu     sync.Mutex
	events []Event
}

// NewMemoryAuditor builds an empty auditor.
func NewMemoryAuditor() *MemoryAuditor {
	return &MemoryAuditor{}
}

// Record implements Auditor.
func (a *MemoryAuditor) Record(_ context.Context, event Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, event)
	return nil
}

// Events returns a copy of the recorded events, in order.
func (a *MemoryAuditor) Events() []Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.events)
}
