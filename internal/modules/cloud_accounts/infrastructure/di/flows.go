package di

import (
	"context"
	"fmt"
	"sync"
	"time"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// flowWindow bounds how long a sign-in counts as pending, a margin over the OAuth client's own timeout. A sign-in whose
// completion never runs (a cancelled flow) stops counting when the window ends.
const flowWindow = 6 * time.Minute

// flow is one sign-in the screen waits for.
type flow struct {
	deadline time.Time
	url      string
}

// flows tracks the browser sign-ins that are pending. It is the source of truth of the "refresh until done" of the cards.
type flows struct {
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]flow
}

func newFlows(now func() time.Time) *flows {
	return &flows{now: now, pending: map[string]flow{}}
}

// Begin marks a sign-in of the account as started.
func (f *flows) Begin(accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending[accountID] = flow{deadline: f.now().Add(flowWindow)}
}

// SetURL records the URL of a started sign-in. A sign-in that already ended keeps no entry, so nothing is recorded for it.
func (f *flows) SetURL(accountID string, url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if current, ok := f.pending[accountID]; ok {
		current.url = url
		f.pending[accountID] = current
	}
}

// End marks the sign-in of the account as finished.
func (f *flows) End(accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pending, accountID)
}

// URL reports whether a sign-in of the account is pending, and the URL it opened. An expired entry is dropped.
func (f *flows) URL(accountID string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.pending[accountID]
	if !ok {
		return "", false
	}
	if f.now().After(current.deadline) {
		delete(f.pending, accountID)
		return "", false
	}
	return current.url, true
}

// watchedOAuth is the OAuth client as the module uses it: each sign-in ends its flow in the tracker after the account has
// been updated, so a card that refreshes after the end shows the final state.
type watchedOAuth struct {
	inner outbound.OAuthClient
	flows *flows
}

var _ outbound.OAuthClient = watchedOAuth{}

// Authorize starts the sign-in and ends its flow in the tracker once the outcome has been recorded.
func (w watchedOAuth) Authorize(ctx context.Context, account models.Account, clientSecret string, complete outbound.CompleteFunc) (string, error) {
	accountID := account.ID()
	url, err := w.inner.Authorize(ctx, account, clientSecret, func(tokens models.TokenSet, err error) {
		complete(tokens, err)
		w.flows.End(accountID)
	})
	if err != nil {
		return "", fmt.Errorf("start the sign-in: %w", err)
	}
	return url, nil
}

// Refresh is the client's refresh, unchanged.
func (w watchedOAuth) Refresh(ctx context.Context, account models.Account, clientSecret string, refreshToken string) (models.TokenSet, error) {
	tokens, err := w.inner.Refresh(ctx, account, clientSecret, refreshToken)
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("refresh the tokens: %w", err)
	}
	return tokens, nil
}
