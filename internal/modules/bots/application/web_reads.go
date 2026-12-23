package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/bots/domain/models"
)

// WebState is what the conversations of a bot know of the web: whether one has read web content, and which addresses it
// has seen. Both are kept in the bot's file, so they survive a restart. Nothing clears them: no use case and no tool does.
type WebState struct{ deps MemoryDeps }

// NewWebState builds the web state over the bots' files.
func NewWebState(deps MemoryDeps) *WebState {
	return &WebState{deps: deps}
}

// Mark records that the session read web content. It fails with ErrMemoryStorage when the bot's file cannot be written.
func (w *WebState) Mark(ctx context.Context, botID string, sessionID string) (err error) {
	_, store, err := openBotMemory(ctx, w.deps, botID)
	if err != nil {
		return fmt.Errorf("mark web read: %w", err)
	}
	defer closeStore(store, &err)
	if err := store.MarkWebRead(ctx, sessionID); err != nil {
		return fmt.Errorf("mark web read: %w", err)
	}
	return nil
}

// Marked reports whether the session read web content. It fails with ErrMemoryStorage when the bot's file cannot be read.
func (w *WebState) Marked(ctx context.Context, botID string, sessionID string) (marked bool, err error) {
	_, store, err := openBotMemory(ctx, w.deps, botID)
	if err != nil {
		return false, fmt.Errorf("read web marks: %w", err)
	}
	defer closeStore(store, &err)
	marked, err = store.WebRead(ctx, sessionID)
	if err != nil {
		return false, fmt.Errorf("read web marks: %w", err)
	}
	return marked, nil
}

// RecordSeen records the canonical addresses the session has seen. An empty list records nothing and opens nothing.
func (w *WebState) RecordSeen(ctx context.Context, botID string, sessionID string, urls []string) (err error) {
	if len(urls) == 0 {
		return nil
	}
	_, store, err := openBotMemory(ctx, w.deps, botID)
	if err != nil {
		return fmt.Errorf("record seen addresses: %w", err)
	}
	defer closeStore(store, &err)
	if err := store.RecordSeenURLs(ctx, sessionID, urls); err != nil {
		return fmt.Errorf("record seen addresses: %w", err)
	}
	return nil
}

// Seen reports whether the session has seen the canonical address. It fails with ErrMemoryStorage when the bot's file
// cannot be read.
func (w *WebState) Seen(ctx context.Context, botID string, sessionID string, url string) (seen bool, err error) {
	_, store, err := openBotMemory(ctx, w.deps, botID)
	if err != nil {
		return false, fmt.Errorf("read seen addresses: %w", err)
	}
	defer closeStore(store, &err)
	seen, err = store.SeenURL(ctx, sessionID, url)
	if err != nil {
		return false, fmt.Errorf("read seen addresses: %w", err)
	}
	return seen, nil
}

// userAddresses returns the canonical addresses a user's words name: the ones the run's conversation may fetch.
func userAddresses(text string) []string {
	return models.WebAddressesInText(text)
}
