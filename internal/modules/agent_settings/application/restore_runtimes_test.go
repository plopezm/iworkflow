package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// storedSnapshots answers Find from a fixed set: pi and claude have a snapshot, codex fails to read, the rest have none.
type storedSnapshots struct {
	outbound.ModelSnapshotRepositoryPort
	failing map[models.AgentRuntime]bool
	stored  map[models.AgentRuntime]bool
}

func (s storedSnapshots) Find(_ context.Context, runtime models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	if s.failing[runtime] {
		return models.ModelSnapshot{}, false, errors.New("boom")
	}
	return models.ModelSnapshot{}, s.stored[runtime], nil
}

type rememberedRuntimes []models.AgentRuntime

func (r *rememberedRuntimes) Remember(runtime models.AgentRuntime) { *r = append(*r, runtime) }

func TestRestoreRuntimesRemembersOnlyTheRuntimesWithASnapshot(t *testing.T) {
	memory := &rememberedRuntimes{}
	snapshots := storedSnapshots{
		failing: map[models.AgentRuntime]bool{models.RuntimeCodex: true},
		stored:  map[models.AgentRuntime]bool{models.RuntimePi: true, models.RuntimeClaude: true},
	}

	NewRestoreRuntimes(snapshots, memory).Execute(context.Background())

	// A runtime without a snapshot may well be installed, so it is left to its probe.
	assert.ElementsMatch(t, rememberedRuntimes{models.RuntimePi, models.RuntimeClaude}, *memory)
}

func TestRestoreRuntimesRemembersNothingOnAFirstInstall(t *testing.T) {
	memory := &rememberedRuntimes{}

	NewRestoreRuntimes(storedSnapshots{}, memory).Execute(context.Background())

	assert.Empty(t, *memory, "with no snapshot at all, every runtime is probed")
}

func TestRestoreRuntimesRemembersNothingWhenEverySnapshotFails(t *testing.T) {
	memory := &rememberedRuntimes{}
	failing := map[models.AgentRuntime]bool{}
	for _, runtime := range models.AllRuntimes() {
		failing[runtime] = true
	}

	NewRestoreRuntimes(storedSnapshots{failing: failing}, memory).Execute(context.Background())

	assert.Empty(t, *memory)
}
