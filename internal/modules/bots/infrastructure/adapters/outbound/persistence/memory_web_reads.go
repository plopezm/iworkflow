package persistence

import (
	"context"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memorygen"
)

// MarkWebRead marks the session as having read web content. Marking a marked session changes nothing.
func (s *memoryStore) MarkWebRead(ctx context.Context, sessionID string) error {
	if err := s.queries.MarkWebRead(ctx, sessionID); err != nil {
		return storageError(err)
	}
	return nil
}

// WebRead reports whether the session is marked.
func (s *memoryStore) WebRead(ctx context.Context, sessionID string) (bool, error) {
	count, err := s.queries.CountWebReads(ctx, sessionID)
	if err != nil {
		return false, storageError(err)
	}
	return count > 0, nil
}

// RecordSeenURLs records the addresses the session has seen. Recording an address twice changes nothing.
func (s *memoryStore) RecordSeenURLs(ctx context.Context, sessionID string, urls []string) error {
	for _, url := range urls {
		if err := s.queries.RecordSeenURL(ctx, memorygen.RecordSeenURLParams{SessionID: sessionID, Url: url}); err != nil {
			return storageError(err)
		}
	}
	return nil
}

// SeenURL reports whether the session has seen the address, exactly.
func (s *memoryStore) SeenURL(ctx context.Context, sessionID string, url string) (bool, error) {
	count, err := s.queries.CountSeenURL(ctx, memorygen.CountSeenURLParams{SessionID: sessionID, Url: url})
	if err != nil {
		return false, storageError(err)
	}
	return count > 0, nil
}
