package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence/gen"
)

// captureKey is the app_preferences key of the switch that asks the agent for a summary block. Only the value "true"
// turns it on.
const captureKey = "summaries.key_points"

// SettingRepository stores the switch as one row of app_preferences.
type SettingRepository struct {
	queries *gen.Queries
}

var _ outbound.SettingStore = (*SettingRepository)(nil)

// NewSettingRepository builds the repository on db.
func NewSettingRepository(db *sql.DB) *SettingRepository {
	return &SettingRepository{queries: gen.New(db)}
}

// Enabled is true only when the switch was stored as "true". Unset, or any other value, it is off: it is off by
// default.
func (r *SettingRepository) Enabled(ctx context.Context) (bool, error) {
	value, err := r.queries.GetSummaryPreference(ctx, captureKey)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the summary setting: %w", err)
	}
	return value == "true", nil
}

// SetEnabled stores the switch.
func (r *SettingRepository) SetEnabled(ctx context.Context, enabled bool) error {
	value := "true"
	if !enabled {
		value = "false"
	}
	if err := r.queries.UpsertSummaryPreference(ctx, gen.UpsertSummaryPreferenceParams{Key: captureKey, Value: value}); err != nil {
		return fmt.Errorf("store the summary setting: %w", err)
	}
	return nil
}
