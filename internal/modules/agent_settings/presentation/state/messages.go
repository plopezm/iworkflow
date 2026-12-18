// Package state builds the view-models of the agent settings screens from the data the handlers
// read. It holds no business logic: the choices and validation live in the use cases.
package state

import "iworkflow/internal/core/i18n"

// User-facing texts. Each one copies the Rust Msg constant of the same name
// (src/modules/agent_settings/presentation/**), so every language keeps the original wording.
var (
	msgAppliesToNewTasksHint = i18n.Msg{
		En: "Changes apply to newly started tasks, not to ones already running or being resumed.",
		Es: "Los cambios se aplican a las tareas nuevas que se inicien, no a las que ya están en marcha ni a las que se reanudan.",
		Zh: "更改适用于新启动的任务，不适用于已在运行或正在恢复的任务。",
		De: "Änderungen gelten für neu gestartete Aufgaben, nicht für bereits laufende oder fortgesetzte.",
		Fr: "Les modifications s'appliquent aux nouvelles tâches démarrées, pas à celles déjà en cours ni à celles qui sont reprises.",
	}
	msgAgent = i18n.Msg{En: "Agent", Es: "Agente", Zh: "智能体", De: "Agent", Fr: "Agent"}
	// msgChooseAgent is the empty choice of the agent selector while no agent is chosen.
	msgChooseAgent     = i18n.Msg{En: "Choose an agent", Es: "Elige un agente", Zh: "请选择智能体", De: "Agent wählen", Fr: "Choisir un agent"}
	msgModel           = i18n.Msg{En: "Model", Es: "Modelo", Zh: "模型", De: "Modell", Fr: "Modèle"}
	msgProfile         = i18n.Msg{En: "Profile", Es: "Perfil", Zh: "配置文件", De: "Profil", Fr: "Profil"}
	msgThinking        = i18n.Msg{En: "Reasoning", Es: "Razonamiento", Zh: "推理", De: "Reasoning", Fr: "Raisonnement"}
	msgDefault         = i18n.Msg{En: "Default", Es: "Por defecto", Zh: "默认", De: "Standard", Fr: "Par défaut"}
	msgActiveSuffix    = i18n.Msg{En: "{name} (active)", Es: "{name} (activo)", Zh: "{name}（当前）", De: "{name} (aktiv)", Fr: "{name} (actif)"}
	msgSessionSettings = i18n.Msg{
		En: "Session Settings",
		Es: "Ajustes de sesión",
		Zh: "会话设置",
		De: "Sitzungseinstellungen",
		Fr: "Paramètres de session",
	}

	msgThinkingOff     = i18n.Msg{En: "No reasoning", Es: "No reasoning", Zh: "无推理", De: "Kein Reasoning", Fr: "Sans raisonnement"}
	msgThinkingMinimal = i18n.Msg{En: "Minimal", Es: "Mínimo", Zh: "最低", De: "Minimal", Fr: "Minimal"}
	msgThinkingLow     = i18n.Msg{En: "Low", Es: "Bajo", Zh: "低", De: "Niedrig", Fr: "Faible"}
	msgThinkingMedium  = i18n.Msg{En: "Medium", Es: "Medium", Zh: "中", De: "Mittel", Fr: "Moyen"}
	msgThinkingHigh    = i18n.Msg{En: "High", Es: "Alto", Zh: "高", De: "Hoch", Fr: "Élevé"}
	msgThinkingXHigh   = i18n.Msg{En: "Very high", Es: "Very high", Zh: "非常高", De: "Sehr hoch", Fr: "Très élevé"}
	msgThinkingMax     = i18n.Msg{En: "Maximum", Es: "Maximum", Zh: "最高", De: "Maximal", Fr: "Maximum"}

	msgResourceLimits      = i18n.Msg{En: "Resource limits", Es: "Límites de recursos", Zh: "资源限制", De: "Ressourcenlimits", Fr: "Limites de ressources"}
	msgLimitAgentResources = i18n.Msg{En: "Limit agent resources", Es: "Limitar recursos del agente", Zh: "限制智能体资源", De: "Agent-Ressourcen begrenzen", Fr: "Limiter les ressources de l'agent"}
	msgNoLimit             = i18n.Msg{En: "no limit", Es: "sin límite", Zh: "无限制", De: "kein Limit", Fr: "sans limite"}
	msgLimitsHelp          = i18n.Msg{
		En: "Limits the RAM and CPU of each task's agent (Linux with systemd only). Each task can set its own values, which take precedence over these. Applies to tasks started or resumed from now on.",
		Es: "Limita la RAM y la CPU del agente de cada tarea (solo Linux con systemd). Cada tarea puede fijar sus propios valores, que prevalecen sobre estos. Se aplica a las tareas que se inicien o reanuden a partir de ahora.",
		Zh: "限制每个任务中智能体的内存和 CPU（仅限使用 systemd 的 Linux）。每个任务可以设置自己的值，并优先于此处的值。适用于从现在起启动或恢复的任务。",
		De: "Begrenzt RAM und CPU des Agents jeder Aufgabe (nur Linux mit systemd). Jede Aufgabe kann eigene Werte festlegen, die Vorrang vor diesen haben. Gilt für Aufgaben, die ab jetzt gestartet oder fortgesetzt werden.",
		Fr: "Limite la RAM et le CPU de l'agent de chaque tâche (Linux avec systemd uniquement). Chaque tâche peut définir ses propres valeurs, qui prévalent sur celles-ci. S'applique aux tâches démarrées ou reprises à partir de maintenant.",
	}
)

var (
	msgRuntimeCardHelp = i18n.Msg{
		En: "The agent that runs new tasks. Only the agents installed on this machine are listed.",
		Es: "El agente que ejecuta las tareas nuevas. Solo se listan los agentes instalados en este equipo.",
		Zh: "运行新任务的智能体。仅列出本机已安装的智能体。",
		De: "Der Agent, der neue Aufgaben ausführt. Es werden nur auf diesem Rechner installierte Agents angezeigt.",
		Fr: "L'agent qui exécute les nouvelles tâches. Seuls les agents installés sur cette machine sont listés.",
	}
	msgRescan = i18n.Msg{En: "Scan again", Es: "Escanear de nuevo", Zh: "重新扫描", De: "Erneut suchen", Fr: "Analyser à nouveau"}

	// msgLoadingModels replaces the model selector while the first listing of the agent is still running.
	msgLoadingModels = i18n.Msg{En: "Loading models…", Es: "Cargando modelos…", Zh: "正在加载模型…", De: "Modelle werden geladen…", Fr: "Chargement des modèles…"}
	// msgRefreshModels is the button that lists the models of the agent again.
	msgRefreshModels = i18n.Msg{En: "Refresh models", Es: "Actualizar modelos", Zh: "刷新模型", De: "Modelle aktualisieren", Fr: "Actualiser les modèles"}
	// msgModelsRefreshFailed is the notice when the last refresh failed and the stored list is still offered.
	msgModelsRefreshFailed = i18n.Msg{
		En: "Last model refresh failed: {error}",
		Es: "La última actualización de modelos falló: {error}",
		Zh: "上次刷新模型失败：{error}",
		De: "Letzte Modell-Aktualisierung fehlgeschlagen: {error}",
		Fr: "Échec de la dernière actualisation des modèles : {error}",
	}
	// msgInstalledAgents prefixes the list of the detected agents.
	msgInstalledAgents  = i18n.Msg{En: "Detected agents", Es: "Agentes detectados", Zh: "已检测到的智能体", De: "Erkannte Agents", Fr: "Agents détectés"}
	msgNoAgentsDetected = i18n.Msg{En: "No installed agent was detected.", Es: "No se ha detectado ningún agente instalado.", Zh: "未检测到已安装的智能体。", De: "Es wurde kein installierter Agent erkannt.", Fr: "Aucun agent installé n'a été détecté."}
)
