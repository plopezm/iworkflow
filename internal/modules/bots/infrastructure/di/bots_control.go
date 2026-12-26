package di

import (
	"fmt"
	"iworkflow/internal/core/guard"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// WithTasks registers the app's tasks for the tasks tool. The composition root (internal/app) passes them here. Without them, and
// the workspace catalog, the tool is not offered.
func WithTasks(tasks outbound.BotTasks) ModuleOption {
	return func(s *moduleSettings) { s.tasks = tasks }
}

// WithWorkspaceRegistry registers the folders the workspaces tool may register. Without it, and the workspace catalog, the tool is
// not offered.
func WithWorkspaceRegistry(registry outbound.WorkspaceRegistry) ModuleOption {
	return func(s *moduleSettings) { s.registry = registry }
}

// controlToolProviders builds the workspaces and tasks tools for the ports the composition root gave. A tool whose ports are missing
// is not offered, so no bot can reach a half-wired action.
func controlToolProviders(settings moduleSettings, gate *application.ToolGate, policy models.WorkspacePolicy) ([]application.ToolProviderFunc, error) {
	var providers []application.ToolProviderFunc
	if settings.workspaces != nil && settings.registry != nil {
		control, err := application.NewWorkspaceControl(application.WorkspaceControlDeps{
			Catalog: settings.workspaces, Registry: settings.registry, Gate: gate, Policy: policy,
		})
		if err != nil {
			return nil, fmt.Errorf("workspace control: %w", err)
		}
		provider, err := tools.NewWorkspaceTools(control)
		if err != nil {
			return nil, fmt.Errorf("workspaces tool: %w", err)
		}
		providers = append(providers, provider)
	}
	if settings.workspaces != nil && settings.tasks != nil {
		control, err := application.NewTaskControl(application.TaskControlDeps{
			Catalog: settings.workspaces, Tasks: settings.tasks, Gate: gate, Protected: guard.SecretPath,
		})
		if err != nil {
			return nil, fmt.Errorf("task control: %w", err)
		}
		provider, err := tools.NewTaskTools(control)
		if err != nil {
			return nil, fmt.Errorf("tasks tool: %w", err)
		}
		providers = append(providers, provider)
	}
	return providers, nil
}
