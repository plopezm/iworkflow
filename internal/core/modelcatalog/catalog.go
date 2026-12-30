// Package modelcatalog is the model listing the agent CLIs share: the aliases Claude Code accepts and the models
// `codex debug models` reports. The agent_settings and bots modules both use it, so neither imports the other.
package modelcatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"
)

const (
	// codexDebugModelsArg is the argument pair that renders the model catalog of `codex` as JSON.
	codexDebugModelsArg = "models"
	// CodexCatalogTimeout bounds `codex debug models`: its catalog is about a megabyte of JSON.
	CodexCatalogTimeout = 30 * time.Second
	// codexListedVisibility is the visibility of the models Codex offers; the other ones are internal.
	codexListedVisibility = "list"
	// codexProvider is the provider the models of Codex are listed under: the CLI reports none.
	codexProvider = "openai"
	// exitCommandNotFound is the exit code POSIX shells (and fish) return for an unknown command.
	exitCommandNotFound = 127
)

// ErrTimeout is the listing error when the CLI does not answer in time.
var ErrTimeout = errors.New("tiempo de espera agotado listando modelos")

// claudeAliases are the models Claude Code takes by alias (`claude --model`): it has no listing command.
var claudeAliases = []string{"fable", "opus", "sonnet", "haiku"}

// ClaudeAliases returns the aliases Claude Code accepts for --model, in the order the screens list them.
func ClaudeAliases() []string { return slices.Clone(claudeAliases) }

// codexCatalog is the part of `codex debug models` the screens read: the slug and the visibility of each model.
type codexCatalog struct {
	Models []struct {
		Slug       string `json:"slug"`
		Visibility string `json:"visibility"`
	} `json:"models"`
}

// CodexModels runs `<bin> debug models` with env as its whole environment and returns the slugs of the models Codex lists,
// in the order the CLI reports them. It is bounded by timeout and by ctx. An executable that is not installed has no
// models: that is not an error. The errors carry the text the screens show, never the environment.
func CodexModels(ctx context.Context, bin string, env []string, timeout time.Duration) ([]string, error) {
	boundedCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(boundedCtx, bin, "debug", codexDebugModelsArg)
	command.Env = env
	// A pipe inherited by a grandchild must not keep Output waiting after the kill.
	command.WaitDelay = time.Second
	output, err := command.Output()
	if err != nil {
		if errors.Is(boundedCtx.Err(), context.DeadlineExceeded) {
			return nil, ErrTimeout
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == exitCommandNotFound {
				return make([]string, 0), nil
			}
			return nil, fmt.Errorf("%s debug models falló: %s", bin, exitErr.Stderr)
		}
		return nil, fmt.Errorf("no se pudo ejecutar %s: %w", bin, err)
	}
	return ParseCodexCatalog(output)
}

// ParseCodexCatalog reads the listed slugs of the answer of `codex debug models`.
func ParseCodexCatalog(output []byte) ([]string, error) {
	var catalog codexCatalog
	if err := json.NewDecoder(bytes.NewReader(output)).Decode(&catalog); err != nil {
		return nil, fmt.Errorf("la lista de modelos de codex no es JSON válido: %w", err)
	}
	result := make([]string, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		if model.Visibility != codexListedVisibility || model.Slug == "" {
			continue
		}
		result = append(result, model.Slug)
	}
	return result, nil
}

// CodexProvider is the provider name Codex models are listed under.
func CodexProvider() string { return codexProvider }
