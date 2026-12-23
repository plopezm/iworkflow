package application

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// ErrUnknownAgent is returned when the chosen agent is not one of the installed ones.
var ErrUnknownAgent = errors.New("the agent is not available")

// AgentOptions is the agent chosen for the summaries and what can be chosen. Models and Thinking levels belong to the
// chosen runtime and are empty while none is chosen.
type AgentOptions struct {
	Choice   outbound.AgentChoice
	Runtimes []string
	Models   []string
	Thinking []string
}

// GetAgentChoice reads the agent chosen for the summaries with the options to change it.
type GetAgentChoice struct {
	settings outbound.SettingStore
	catalog  outbound.AgentCatalog
}

// NewGetAgentChoice builds the use case.
func NewGetAgentChoice(settings outbound.SettingStore, catalog outbound.AgentCatalog) *GetAgentChoice {
	return &GetAgentChoice{settings: settings, catalog: catalog}
}

// Execute returns the stored choice and the catalog. A catalog that cannot be read leaves the options empty: the
// stored choice is still shown.
func (u *GetAgentChoice) Execute(ctx context.Context) (AgentOptions, error) {
	choice, err := u.settings.Choice(ctx)
	if err != nil {
		return AgentOptions{}, fmt.Errorf("read the summary agent: %w", err)
	}
	options := AgentOptions{Choice: choice, Runtimes: []string{}, Models: []string{}, Thinking: []string{}}
	if runtimes, err := u.catalog.Runtimes(ctx); err == nil {
		options.Runtimes = runtimes
	}
	if choice.Runtime != "" {
		if models, err := u.catalog.Models(ctx, choice.Runtime); err == nil {
			options.Models = models
		}
		if levels, err := u.catalog.Thinking(ctx, choice.Runtime); err == nil {
			options.Thinking = levels
		}
	}
	return options, nil
}

// SetAgentChoice stores the agent chosen for the summaries.
type SetAgentChoice struct {
	settings outbound.SettingStore
	catalog  outbound.AgentCatalog
}

// NewSetAgentChoice builds the use case.
func NewSetAgentChoice(settings outbound.SettingStore, catalog outbound.AgentCatalog) *SetAgentChoice {
	return &SetAgentChoice{settings: settings, catalog: catalog}
}

// Execute validates and stores the choice. A runtime that is not installed is ErrUnknownAgent and nothing is stored.
// A model or an effort level that the runtime does not offer is dropped, since changing the runtime leaves the old one
// stale; so is any model or effort without a runtime.
func (u *SetAgentChoice) Execute(ctx context.Context, choice outbound.AgentChoice) error {
	if choice.Runtime == "" {
		choice.Model = ""
		choice.Thinking = ""
	} else {
		runtimes, err := u.catalog.Runtimes(ctx)
		if err != nil {
			return fmt.Errorf("list the agents: %w", err)
		}
		if !slices.Contains(runtimes, choice.Runtime) {
			return fmt.Errorf("%w: %s", ErrUnknownAgent, choice.Runtime)
		}
		if choice.Model != "" {
			models, err := u.catalog.Models(ctx, choice.Runtime)
			if err != nil || !slices.Contains(models, choice.Model) {
				choice.Model = ""
			}
		}
		if choice.Thinking != "" {
			levels, err := u.catalog.Thinking(ctx, choice.Runtime)
			if err != nil || !slices.Contains(levels, choice.Thinking) {
				choice.Thinking = ""
			}
		}
	}
	if err := u.settings.SetChoice(ctx, choice); err != nil {
		return fmt.Errorf("store the summary agent: %w", err)
	}
	return nil
}
