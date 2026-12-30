package cli

import (
	"context"
	"time"

	corecatalog "iworkflow/internal/core/modelcatalog"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// codexCatalogTimeout bounds `codex debug models`. The listing itself lives in the shared core catalog, which the bots module
// uses too.
const codexCatalogTimeout = corecatalog.CodexCatalogTimeout

// listCodexModels returns the models Codex lists, under the provider name the CLI is listed with. The CLI runs with vars as its
// whole environment. An executable that is not installed has no models.
func listCodexModels(ctx context.Context, bin string, vars []string, timeout time.Duration) ([]models.ModelRef, error) {
	slugs, err := corecatalog.CodexModels(ctx, bin, vars, timeout)
	if err != nil {
		return nil, agenterrors.Catalog(err.Error()) //nolint:wrapcheck // domain constructor returns a domain error
	}
	result := make([]models.ModelRef, 0, len(slugs))
	for _, slug := range slugs {
		result = append(result, models.ModelRef{Provider: corecatalog.CodexProvider(), Model: slug})
	}
	return result, nil
}
