package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

const (
	// codexProvider is the provider the models of Codex are listed under: the CLI reports none.
	codexProvider = "openai"
	// codexDebugModelsArg is the argument pair that renders the model catalog of `codex` as JSON.
	codexDebugModelsArg = "models"
	// codexCatalogTimeout bounds `codex debug models`: its catalog is about a megabyte of JSON.
	codexCatalogTimeout = 30 * time.Second
	// codexListedVisibility is the visibility of the models Codex offers; the other ones are internal.
	codexListedVisibility = "list"
)

// codexCatalog is the part of `codex debug models` the screens read: the slug and the visibility of each model.
type codexCatalog struct {
	Models []struct {
		Slug       string `json:"slug"`
		Visibility string `json:"visibility"`
	} `json:"models"`
}

// listCodexModels runs `<bin> debug models` and returns the models with the listed visibility, in the order the CLI reports
// them. The CLI runs with vars as its whole environment. An executable that is not installed has no models.
func listCodexModels(ctx context.Context, bin string, vars []string, timeout time.Duration) ([]models.ModelRef, error) {
	boundedCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(boundedCtx, bin, "debug", codexDebugModelsArg)
	command.Env = vars
	// A pipe inherited by a grandchild must not keep Output waiting after the kill.
	command.WaitDelay = time.Second
	output, err := command.Output()
	if err != nil {
		if errors.Is(boundedCtx.Err(), context.DeadlineExceeded) {
			return nil, agenterrors.Catalog(timeoutMessage) //nolint:wrapcheck // domain constructor returns a domain error
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == exitCommandNotFound {
				return make([]models.ModelRef, 0), nil
			}
			return nil, agenterrors.Catalog(fmt.Sprintf("%s debug models falló: %s", bin, exitErr.Stderr)) //nolint:wrapcheck // domain constructor returns a domain error
		}
		return nil, agenterrors.Catalog(fmt.Sprintf("no se pudo ejecutar %s: %v", bin, err)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return parseCodexCatalog(output)
}

// parseCodexCatalog reads the listed models of the answer of `codex debug models`.
func parseCodexCatalog(output []byte) ([]models.ModelRef, error) {
	var catalog codexCatalog
	if err := json.NewDecoder(bytes.NewReader(output)).Decode(&catalog); err != nil {
		return nil, agenterrors.Catalog(fmt.Sprintf("la lista de modelos de codex no es JSON válido: %v", err)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	result := make([]models.ModelRef, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		if model.Visibility != codexListedVisibility || model.Slug == "" {
			continue
		}
		result = append(result, models.ModelRef{Provider: codexProvider, Model: model.Slug})
	}
	return result, nil
}
