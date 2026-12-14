package components

import "iworkflow/internal/core/i18n"

// User-visible texts of the first-run agent prompt. The agent names are the runtime identifiers shown as they are.
var (
	msgAgentPromptTitle = i18n.Msg{
		En: "Which agent do you want to use?",
		Es: "¿Qué agente quieres usar?",
		Zh: "你想使用哪个代理？",
		De: "Welchen Agenten möchtest du nutzen?",
		Fr: "Quel agent voulez-vous utiliser ?",
	}
	msgAgentPromptIntro = i18n.Msg{
		En: "Choose one of the agents installed on this computer. New tasks run with it.",
		Es: "Elige uno de los agentes instalados en este equipo. Las tareas nuevas se ejecutan con él.",
		Zh: "选择本机已安装的一个代理。新任务将使用它运行。",
		De: "Wähle einen der auf diesem Computer installierten Agenten. Neue Aufgaben laufen mit ihm.",
		Fr: "Choisissez l'un des agents installés sur cet ordinateur. Les nouvelles tâches s'exécutent avec lui.",
	}
	msgAgentPromptFooter = i18n.Msg{
		En: "You can change it later in the agent selector of the sidebar.",
		Es: "Puedes cambiarlo más adelante en el selector de agente de la barra lateral.",
		Zh: "之后可以在侧边栏的代理选择器中更改。",
		De: "Du kannst ihn später im Agenten-Auswahlfeld der Seitenleiste ändern.",
		Fr: "Vous pouvez le modifier plus tard dans le sélecteur d'agent de la barre latérale.",
	}
)
