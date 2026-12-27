package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// codexDebugModelsFixture is the output of `codex debug models` of codex-cli 0.180.0, trimmed to five models (three listed,
// two hidden). The fields are the real ones.
const codexDebugModelsFixture = "testdata/codex_debug_models.json"

// fakeCodexModels writes a stand-in for `codex` that answers `debug models` with the fixture, and fails any other call.
func fakeCodexModels(t *testing.T, answer string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\nif [ \"$1\" != debug ] || [ \"$2\" != models ]; then echo \"unexpected call: $*\" >&2; exit 3; fi\n" + answer
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755)) //nolint:gosec // a test stand-in must be executable
	return bin
}

func fixtureAnswer(t *testing.T) string {
	t.Helper()
	absolute, err := filepath.Abs(codexDebugModelsFixture)
	require.NoError(t, err)
	return "cat '" + absolute + "'\n"
}

func TestCodexModelsAreTheListedModelsOfCodexDebugModelsInItsOrder(t *testing.T) {
	bin := fakeCodexModels(t, fixtureAnswer(t))
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimeCodex: bin})

	list, err := adapter.List(context.Background(), models.RuntimeCodex)

	require.NoError(t, err)
	require.Equal(t, []models.ModelRef{
		{Provider: "openai", Model: "gpt-6-luna"},
		{Provider: "openai", Model: "gpt-5.6-terra"},
		{Provider: "openai", Model: "gpt-5.5"},
	}, list, "the hidden models of the catalog are not offered")
}

func TestCodexFetchReportsTheExecutableThatAnswered(t *testing.T) {
	bin := fakeCodexModels(t, fixtureAnswer(t))
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimeCodex: bin})

	listing, err := adapter.Fetch(context.Background(), models.RuntimeCodex)

	require.NoError(t, err)
	require.Equal(t, bin, listing.Bin)
	require.Len(t, listing.Models, 3)
}

func TestCodexWithoutAnExecutableHasNoModels(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{})

	list, err := adapter.List(context.Background(), models.RuntimeCodex)

	require.NoError(t, err)
	require.Empty(t, list)
}

func TestCodexFailingListingReportsItsStderr(t *testing.T) {
	bin := fakeCodexModels(t, "echo 'catalog broken' >&2\nexit 2\n")
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimeCodex: bin})

	_, err := adapter.List(context.Background(), models.RuntimeCodex)

	require.ErrorContains(t, err, "catalog broken")
}

func TestEveryLevelOfAListedCodexModelIsOneTheRuntimeOffers(t *testing.T) {
	raw, err := os.ReadFile(codexDebugModelsFixture)
	require.NoError(t, err)
	var catalog struct {
		Models []struct {
			Visibility string `json:"visibility"`
			Levels     []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	require.NoError(t, json.Unmarshal(raw, &catalog))

	offered := map[string]bool{}
	for _, level := range models.SupportedBy(models.RuntimeCodex) {
		offered[string(level)] = true
	}
	listed := 0
	for _, model := range catalog.Models {
		if model.Visibility != "list" {
			continue
		}
		listed++
		for _, level := range model.Levels {
			require.True(t, offered[level.Effort], "the CLI reports %q, which the codex runtime does not offer", level.Effort)
		}
	}
	require.Equal(t, 3, listed)
}
