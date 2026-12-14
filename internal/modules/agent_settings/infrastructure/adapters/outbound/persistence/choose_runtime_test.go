package persistence_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence"
)

// Spec no-default-agent S1/S3/S4: the first answer stores the agent, nothing else in the settings changes, and a
// stored agent is never overwritten.

func TestChooseRuntimeStoresTheAgentWhenNoneIsStoredYet(t *testing.T) {
	adapter := persistence.NewAgentSettingsRepositoryAdapter(dbtest.New(t))

	stored, err := adapter.ChooseRuntimeIfUnset(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	assert.True(t, stored)
	settings, err := adapter.Get(context.Background())
	require.NoError(t, err)
	require.NotNil(t, settings.Runtime)
	assert.Equal(t, models.RuntimePi, *settings.Runtime)
}

func TestChooseRuntimeKeepsTheOtherSettingsOfTheRow(t *testing.T) {
	adapter := persistence.NewAgentSettingsRepositoryAdapter(dbtest.New(t))
	thinking := models.ThinkingHigh
	profile, err := models.ParseProfileName("Claude")
	require.NoError(t, err)
	memory := uint32(2048)
	existing := models.AgentSettings{
		Model:          &models.ModelRef{Provider: "anthropic", Model: "claude-5"},
		Profile:        &profile,
		Thinking:       &thinking,
		MemoryLimitMB:  &memory,
		LimitsDisabled: true,
	}
	require.NoError(t, adapter.Save(context.Background(), existing))

	stored, err := adapter.ChooseRuntimeIfUnset(context.Background(), models.RuntimeClaude)

	require.NoError(t, err)
	assert.True(t, stored)
	settings, err := adapter.Get(context.Background())
	require.NoError(t, err)
	require.NotNil(t, settings.Runtime)
	assert.Equal(t, models.RuntimeClaude, *settings.Runtime)
	existing.Runtime = settings.Runtime
	assert.Equal(t, existing, settings, "only the runtime column is written")
}

func TestChooseRuntimeNeverOverwritesAStoredAgent(t *testing.T) {
	adapter := persistence.NewAgentSettingsRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	_, err := adapter.ChooseRuntimeIfUnset(ctx, models.RuntimePi)
	require.NoError(t, err)

	stored, err := adapter.ChooseRuntimeIfUnset(ctx, models.RuntimeClaude)

	require.NoError(t, err)
	assert.False(t, stored, "the second answer is refused")
	settings, err := adapter.Get(ctx)
	require.NoError(t, err)
	require.NotNil(t, settings.Runtime)
	assert.Equal(t, models.RuntimePi, *settings.Runtime)
}

// Concurrent first answers: the check and the write are one statement, so exactly one of them is stored.
func TestChooseRuntimeConcurrentFirstAnswersStoreExactlyOne(t *testing.T) {
	adapter := persistence.NewAgentSettingsRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	candidates := []models.AgentRuntime{models.RuntimePi, models.RuntimeClaude, models.RuntimeCursor, models.RuntimeGentleShell}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []models.AgentRuntime
	)
	for _, runtime := range candidates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stored, err := adapter.ChooseRuntimeIfUnset(ctx, runtime)
			assert.NoError(t, err)
			if stored {
				mu.Lock()
				winners = append(winners, runtime)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	require.Len(t, winners, 1, "exactly one first answer is stored")
	settings, err := adapter.Get(ctx)
	require.NoError(t, err)
	require.NotNil(t, settings.Runtime)
	assert.Equal(t, winners[0], *settings.Runtime)
}
