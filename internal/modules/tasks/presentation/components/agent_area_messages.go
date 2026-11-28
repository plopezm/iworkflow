package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/state"
)

var msgAgentStarting = i18n.Msg{
	En: "Starting the agent terminal…",
	Es: "Iniciando la terminal del agente…",
	Zh: "正在启动智能体终端…",
	De: "Agenten-Terminal wird gestartet…",
	Fr: "Démarrage du terminal de l'agent…",
}

// agentAreaAttrs are the attributes of the wrapper of the agent area: none, unless the area is a placeholder that refreshes.
func agentAreaAttrs(view state.TaskDetailView) templ.Attributes {
	refresh := state.AgentAreaRefresh(view)
	if refresh == nil {
		return templ.Attributes{}
	}
	attrs := templ.Attributes{}
	for key, value := range refresh {
		attrs[key] = value
	}
	return attrs
}
