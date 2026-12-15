package components

import "iworkflow/internal/core/i18n"

// Texts of the subagents panel, copied from the Rust subagents_panel.rs and task_actions.rs Msg constants.
var (
	msgSubagents         = i18n.Msg{En: "Subagents", Es: "Subagentes", Zh: "子智能体", De: "Subagents", Fr: "Sous-agents"}
	msgTotalWorking      = i18n.Msg{En: "working", Es: "activos", Zh: "运行中", De: "aktiv", Fr: "actifs"}
	msgTotalWaiting      = i18n.Msg{En: "waiting", Es: "en espera", Zh: "等待中", De: "wartend", Fr: "en attente"}
	msgTotalFinished     = i18n.Msg{En: "finished", Es: "terminados", Zh: "已结束", De: "beendet", Fr: "terminés"}
	msgTotalTools        = i18n.Msg{En: "tool calls", Es: "tool calls", Zh: "工具调用", De: "Tool-Aufrufe", Fr: "appels d’outils"}
	msgNow               = i18n.Msg{En: "Now", Es: "Ahora", Zh: "当前", De: "Jetzt", Fr: "Maintenant"}
	msgTeamLog           = i18n.Msg{En: "Subagent log", Es: "Log del subagente", Zh: "子智能体日志", De: "Subagent-Log", Fr: "Journal du sous-agent"}
	msgTeamList          = i18n.Msg{En: "Subagents", Es: "Subagentes", Zh: "子智能体", De: "Subagents", Fr: "Sous-agents"}
	msgSubagentReasoning = i18n.Msg{En: "Reasoning", Es: "Razonamiento", Zh: "推理", De: "Überlegung", Fr: "Raisonnement"}
	msgSubagentsEmpty    = i18n.Msg{En: "This agent has not launched any subagents.", Es: "Este agente no ha lanzado subagentes.", Zh: "此智能体尚未启动任何子智能体。", De: "Dieser Agent hat noch keine Subagents gestartet.", Fr: "Cet agent n’a lancé aucun sous-agent."}
	msgStatusQueued      = i18n.Msg{En: "Queued", Es: "En cola", Zh: "排队中", De: "In Warteschlange", Fr: "En file d’attente"}
	msgStatusRunning     = i18n.Msg{En: "Running", Es: "Ejecutando", Zh: "运行中", De: "Läuft", Fr: "En cours d’exécution"}
	msgStatusWaiting     = i18n.Msg{En: "Waiting", Es: "Esperando", Zh: "等待中", De: "Wartet", Fr: "En attente"}
	msgStatusCompleted   = i18n.Msg{En: "Completed", Es: "Completado", Zh: "已完成", De: "Abgeschlossen", Fr: "Terminé"}
	msgStatusFailed      = i18n.Msg{En: "Failed", Es: "Fallido", Zh: "失败", De: "Fehlgeschlagen", Fr: "Échoué"}
	msgStatusCancelled   = i18n.Msg{En: "Cancelled", Es: "Cancelado", Zh: "已取消", De: "Abgebrochen", Fr: "Annulé"}
	msgStatusTimedOut    = i18n.Msg{En: "Timed out", Es: "Tiempo agotado", Zh: "已超时", De: "Zeitüberschreitung", Fr: "Délai dépassé"}
	msgStatusUnknown     = i18n.Msg{En: "Unknown", Es: "Desconocido", Zh: "未知", De: "Unbekannt", Fr: "Inconnu"}
	msgActivitySummary   = i18n.Msg{En: "{turns} turns · {tools} tools", Es: "{turns} turnos · {tools} herramientas", Zh: "{turns} 轮 · {tools} 个工具", De: "{turns} Durchgänge · {tools} Werkzeuge", Fr: "{turns} tours · {tools} outils"}
	msgBadgeRunning      = i18n.Msg{En: "running", Es: "ejecutando", Zh: "运行中", De: "läuft", Fr: "en cours"}
	msgBadgeError        = i18n.Msg{En: "error", Es: "error", Zh: "错误", De: "Fehler", Fr: "erreur"}
	msgSubagentActivity  = i18n.Msg{En: "Activity", Es: "Actividad", Zh: "活动", De: "Aktivität", Fr: "Activité"}
	msgSubagentInfo      = i18n.Msg{En: "Subagent info", Es: "Info del subagente", Zh: "子智能体信息", De: "Subagent-Infos", Fr: "Infos du sous-agent"}
	msgSubagentGone      = i18n.Msg{En: "This subagent is no longer in the list of the task.", Es: "Este subagente ya no está en la lista de la tarea.", Zh: "此子智能体已不在任务列表中。", De: "Dieser Subagent ist nicht mehr in der Liste der Aufgabe.", Fr: "Ce sous-agent n’est plus dans la liste de la tâche."}
	msgSubagentTitle     = i18n.Msg{En: "Subagent", Es: "Subagente", Zh: "子智能体", De: "Subagent", Fr: "Sous-agent"}
)
