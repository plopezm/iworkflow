package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// failingSnapshots fails every read.
type failingSnapshots struct{}

func (*failingSnapshots) Find(context.Context, models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	return models.ModelSnapshot{}, false, errors.New("disk gone")
}

func (*failingSnapshots) SaveSuccess(context.Context, models.AgentRuntime, string, []models.ModelRef, time.Time) error {
	return nil
}

func (*failingSnapshots) Delete(context.Context, models.AgentRuntime) error {
	return errors.New("disk gone")
}

func (*failingSnapshots) SaveFailure(context.Context, models.AgentRuntime, string, time.Time) error {
	return nil
}

func TestGetModelCatalogStatusReportsTheStoredState(t *testing.T) {
	fetched := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	failedAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	list := []models.ModelRef{{Provider: "anthropic", Model: "claude-5"}}

	tests := []struct {
		name      string
		prepare   func(*fakeSnapshots)
		pending   bool
		lastError string
		fetchedAt time.Time
	}{
		{
			name:    "never refreshed is pending",
			prepare: func(*fakeSnapshots) {},
			pending: true,
		},
		{
			name: "a list that succeeded is not pending and has no error",
			prepare: func(s *fakeSnapshots) {
				_ = s.SaveSuccess(context.Background(), models.RuntimePi, "pi", list, fetched) //nolint:errcheck // in-memory fake
			},
			fetchedAt: fetched,
		},
		{
			name: "a list kept after a failed refresh reports the error with its fetch time",
			prepare: func(s *fakeSnapshots) {
				_ = s.SaveSuccess(context.Background(), models.RuntimePi, "pi", list, fetched)                  //nolint:errcheck // in-memory fake
				_ = s.SaveFailure(context.Background(), models.RuntimePi, "tiempo de espera agotado", failedAt) //nolint:errcheck // in-memory fake
			},
			lastError: "tiempo de espera agotado",
			fetchedAt: fetched,
		},
		{
			name: "only a failure is not pending: the error is the state",
			prepare: func(s *fakeSnapshots) {
				_ = s.SaveFailure(context.Background(), models.RuntimePi, "agente roto", failedAt) //nolint:errcheck // in-memory fake
			},
			lastError: "agente roto",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshots := newFakeSnapshots()
			tt.prepare(snapshots)
			useCase := application.NewGetModelCatalogStatus(snapshots)

			status, err := useCase.Execute(context.Background(), models.RuntimePi)

			require.NoError(t, err)
			require.Equal(t, tt.pending, status.Pending)
			require.Equal(t, tt.lastError, status.LastError)
			require.True(t, tt.fetchedAt.Equal(status.FetchedAt), "fetched at %v", status.FetchedAt)
		})
	}
}

func TestGetModelCatalogStatusWrapsAReadFailureAsARepositoryError(t *testing.T) {
	useCase := application.NewGetModelCatalogStatus(&failingSnapshots{})

	_, err := useCase.Execute(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrRepository)
	require.ErrorContains(t, err, "disk gone")
}
