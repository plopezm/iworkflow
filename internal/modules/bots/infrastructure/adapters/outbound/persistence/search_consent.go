package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// SearchConsent stores the answer to the first-run question about the managed search instance.
type SearchConsent struct {
	queries *gen.Queries
}

var _ outbound.SearchConsentStore = (*SearchConsent)(nil)

// NewSearchConsent builds the store on an open database.
func NewSearchConsent(db *sql.DB) *SearchConsent { return &SearchConsent{queries: gen.New(db)} }

// GetSearchConsent returns the stored answer; answered is false while nobody has answered.
func (c *SearchConsent) GetSearchConsent(ctx context.Context) (enabled bool, answered bool, err error) {
	value, err := c.queries.GetSearchConsent(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("get search consent: %w", err)
	}
	return value == 1, true, nil
}

// SaveSearchConsent stores the answer, replacing an earlier one.
func (c *SearchConsent) SaveSearchConsent(ctx context.Context, enabled bool) error {
	if err := c.queries.UpsertSearchConsent(ctx, consentValue(enabled)); err != nil {
		return fmt.Errorf("save search consent: %w", err)
	}
	return nil
}

// ChooseSearchConsent stores the answer only when none is stored. It reports whether it stored it.
func (c *SearchConsent) ChooseSearchConsent(ctx context.Context, enabled bool) (bool, error) {
	n, err := c.queries.InsertSearchConsent(ctx, consentValue(enabled))
	if err != nil {
		return false, fmt.Errorf("choose search consent: %w", err)
	}
	return n == 1, nil
}

func consentValue(enabled bool) int64 {
	if enabled {
		return 1
	}
	return 0
}
