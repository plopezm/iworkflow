package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence/gen"
)

// captureKey is the app_preferences key of the switch that makes the summaries use an agent. Only the value "true"
// turns it on.
const captureKey = "summaries.use_agent"

// runtimeKey, modelKey and thinkingKey are the app_preferences keys of the agent chosen for the summaries. An empty or
// missing value means the default of the workspace.
const (
	runtimeKey  = "summaries.agent_runtime"
	modelKey    = "summaries.agent_model"
	thinkingKey = "summaries.agent_thinking"
)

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

// Choice returns the stored agent; unset values are empty.
func (r *SettingRepository) Choice(ctx context.Context) (outbound.AgentChoice, error) {
	runtime, err := r.value(ctx, runtimeKey)
	if err != nil {
		return outbound.AgentChoice{}, err
	}
	model, err := r.value(ctx, modelKey)
	if err != nil {
		return outbound.AgentChoice{}, err
	}
	thinking, err := r.value(ctx, thinkingKey)
	if err != nil {
		return outbound.AgentChoice{}, err
	}
	return outbound.AgentChoice{Runtime: runtime, Model: model, Thinking: thinking}, nil
}

// SetChoice stores the agent.
func (r *SettingRepository) SetChoice(ctx context.Context, choice outbound.AgentChoice) error {
	for key, value := range map[string]string{runtimeKey: choice.Runtime, modelKey: choice.Model, thinkingKey: choice.Thinking} {
		if err := r.queries.UpsertSummaryPreference(ctx, gen.UpsertSummaryPreferenceParams{Key: key, Value: value}); err != nil {
			return fmt.Errorf("store the summary agent: %w", err)
		}
	}
	return nil
}

// value reads one key; a key that was never stored is empty.
func (r *SettingRepository) value(ctx context.Context, key string) (string, error) {
	value, err := r.queries.GetSummaryPreference(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the summary agent: %w", err)
	}
	return value, nil
}
