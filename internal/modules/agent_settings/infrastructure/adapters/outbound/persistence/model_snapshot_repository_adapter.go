package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence/gen"
)

// snapshotTimeLayout is how the snapshot times are stored: UTC, RFC 3339 with nanoseconds. The width of the fraction
// varies, so the text is not meant for ordering; no query sorts on it.
const snapshotTimeLayout = time.RFC3339Nano

// ModelSnapshotRepositoryAdapter stores the model list of each runtime in agent_model_catalog.
type ModelSnapshotRepositoryAdapter struct {
	queries *gen.Queries
}

var _ outbound.ModelSnapshotRepositoryPort = (*ModelSnapshotRepositoryAdapter)(nil)

// NewModelSnapshotRepositoryAdapter builds the adapter over an open database.
func NewModelSnapshotRepositoryAdapter(db *sql.DB) *ModelSnapshotRepositoryAdapter {
	return &ModelSnapshotRepositoryAdapter{queries: gen.New(db)}
}

// Find returns the stored snapshot of runtime.
func (a *ModelSnapshotRepositoryAdapter) Find(ctx context.Context, runtime models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	row, err := a.queries.FindModelSnapshot(ctx, string(runtime))
	if errors.Is(err, sql.ErrNoRows) {
		return models.ModelSnapshot{}, false, nil
	}
	if err != nil {
		return models.ModelSnapshot{}, false, agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	snapshot, err := snapshotFromRow(row)
	if err != nil {
		return models.ModelSnapshot{}, false, agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return snapshot, true, nil
}

// SaveSuccess replaces the list of runtime and clears its error.
func (a *ModelSnapshotRepositoryAdapter) SaveSuccess(ctx context.Context, runtime models.AgentRuntime, bin string, list []models.ModelRef, at time.Time) error {
	encoded, err := json.Marshal(refsToJSON(list))
	if err != nil {
		return agenterrors.Repository(fmt.Errorf("encode models: %w", err)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	err = a.queries.SaveModelSnapshotSuccess(ctx, gen.SaveModelSnapshotSuccessParams{
		Runtime:   string(runtime),
		Bin:       bin,
		Models:    string(encoded),
		FetchedAt: sql.NullString{String: formatSnapshotTime(at), Valid: true},
	})
	if err != nil {
		return agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return nil
}

// Delete removes the stored snapshot of runtime; a runtime with none is left as it is.
func (a *ModelSnapshotRepositoryAdapter) Delete(ctx context.Context, runtime models.AgentRuntime) error {
	if err := a.queries.DeleteModelSnapshot(ctx, string(runtime)); err != nil {
		return agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return nil
}

// SaveFailure records the error and keeps the last good list.
func (a *ModelSnapshotRepositoryAdapter) SaveFailure(ctx context.Context, runtime models.AgentRuntime, message string, at time.Time) error {
	err := a.queries.SaveModelSnapshotFailure(ctx, gen.SaveModelSnapshotFailureParams{
		Runtime:     string(runtime),
		LastError:   message,
		LastErrorAt: sql.NullString{String: formatSnapshotTime(at), Valid: true},
	})
	if err != nil {
		return agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return nil
}

// modelRefJSON is the stored shape of a model, independent from the domain struct.
type modelRefJSON struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func refsToJSON(list []models.ModelRef) []modelRefJSON {
	result := make([]modelRefJSON, 0, len(list))
	for _, ref := range list {
		result = append(result, modelRefJSON{Provider: ref.Provider, Model: ref.Model})
	}
	return result
}

func snapshotFromRow(row gen.AgentModelCatalog) (models.ModelSnapshot, error) {
	var stored []modelRefJSON
	if err := json.Unmarshal([]byte(row.Models), &stored); err != nil {
		return models.ModelSnapshot{}, fmt.Errorf("decode stored models of %s: %w", row.Runtime, err)
	}
	list := make([]models.ModelRef, 0, len(stored))
	for _, ref := range stored {
		list = append(list, models.ModelRef{Provider: ref.Provider, Model: ref.Model})
	}
	fetchedAt, err := parseSnapshotTime(row.FetchedAt)
	if err != nil {
		return models.ModelSnapshot{}, err
	}
	errorAt, err := parseSnapshotTime(row.LastErrorAt)
	if err != nil {
		return models.ModelSnapshot{}, err
	}
	return models.ModelSnapshot{
		Runtime:     models.AgentRuntime(row.Runtime),
		Models:      list,
		Bin:         row.Bin,
		FetchedAt:   fetchedAt,
		LastError:   row.LastError,
		LastErrorAt: errorAt,
	}, nil
}

func formatSnapshotTime(at time.Time) string {
	return at.UTC().Format(snapshotTimeLayout)
}

func parseSnapshotTime(raw sql.NullString) (time.Time, error) {
	if !raw.Valid || raw.String == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(snapshotTimeLayout, raw.String)
	if err != nil {
		return time.Time{}, fmt.Errorf("decode snapshot time %q: %w", raw.String, err)
	}
	return parsed, nil
}
