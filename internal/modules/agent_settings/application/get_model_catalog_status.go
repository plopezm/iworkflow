package application

import (
	"context"
	"time"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// ModelCatalogStatus is what the screens show of the stored model list of one runtime.
type ModelCatalogStatus struct {
	// Pending is true while no refresh has answered yet: the first listing is still to come.
	Pending bool
	// LastError is the message of the latest failed refresh; empty after a successful one.
	LastError string
	// FetchedAt is when the stored list was obtained; zero when no refresh has succeeded.
	FetchedAt time.Time
}

// GetModelCatalogStatus reads the stored state of the model list of a runtime. It never runs an agent.
type GetModelCatalogStatus struct {
	snapshots outbound.ModelSnapshotRepositoryPort
}

// NewGetModelCatalogStatus builds the use case.
func NewGetModelCatalogStatus(snapshots outbound.ModelSnapshotRepositoryPort) *GetModelCatalogStatus {
	return &GetModelCatalogStatus{snapshots: snapshots}
}

// Execute returns the stored state of runtime. A runtime that was never refreshed is pending.
func (u *GetModelCatalogStatus) Execute(ctx context.Context, runtime models.AgentRuntime) (ModelCatalogStatus, error) {
	snapshot, found, err := u.snapshots.Find(ctx, runtime)
	if err != nil {
		return ModelCatalogStatus{}, agenterrors.Repository(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	if !found {
		return ModelCatalogStatus{Pending: true}, nil
	}
	return ModelCatalogStatus{
		Pending:   !snapshot.HasModels() && snapshot.LastError == "",
		LastError: snapshot.LastError,
		FetchedAt: snapshot.FetchedAt,
	}, nil
}
