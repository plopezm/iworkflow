package app

import (
	"context"
	"fmt"

	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	prefsapp "iworkflow/internal/modules/preferences/application"
	prefsmodels "iworkflow/internal/modules/preferences/domain/models"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// taskViewModeBridge gives the tasks module the default agent mode of the user, as its outbound port defines it.
// The tasks module does not import the preferences module, so the composition root wires the two together here.
type taskViewModeBridge struct {
	get *prefsapp.GetDefaultAgentMode
}

var _ tasksoutbound.AgentViewModeDefault = (*taskViewModeBridge)(nil)

// newTaskViewModeBridge builds the bridge over the preferences use case that reads the default agent mode.
func newTaskViewModeBridge(get *prefsapp.GetDefaultAgentMode) *taskViewModeBridge {
	return &taskViewModeBridge{get: get}
}

// Default returns the view mode a new task takes: terminal when the user chose it, chat otherwise. A failed read
// comes back with chat, the safe default, next to the error.
func (b *taskViewModeBridge) Default(ctx context.Context) (tasksmodels.AgentViewMode, error) {
	mode, err := b.get.Execute(ctx)
	if err != nil {
		return tasksmodels.AgentViewModeChat, fmt.Errorf("read the default agent mode: %w", err)
	}
	if mode == prefsmodels.DefaultAgentModeTerminal {
		return tasksmodels.AgentViewModeTerminal, nil
	}
	return tasksmodels.AgentViewModeChat, nil
}

// taskRuntimeDefaultBridge gives the tasks module the default agent of the user, which the agent settings store. The tasks
// module does not import the agent settings module, so the composition root wires the two together here.
type taskRuntimeDefaultBridge struct {
	get *agentsettingsapp.GetAgentSettings
}

var _ tasksoutbound.AgentRuntimeDefault = (*taskRuntimeDefaultBridge)(nil)

// DefaultRuntime returns the default agent identifier, or empty when no agent is chosen.
func (b *taskRuntimeDefaultBridge) DefaultRuntime(ctx context.Context) (string, error) {
	settings, err := b.get.Execute(ctx)
	if err != nil {
		return "", fmt.Errorf("read the default agent: %w", err)
	}
	if settings.Runtime == nil {
		return "", nil
	}
	return string(*settings.Runtime), nil
}
