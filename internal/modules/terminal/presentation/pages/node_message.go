package pages

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// msgNodeNotReady is the reason a task terminal is refused when the task runs on an irelay node that cannot open it yet.
var msgNodeNotReady = i18n.Msg{
	En: "The terminal of a task that runs on another PC is not available yet",
	Es: "La terminal de una tarea que se ejecuta en otro PC todavía no está disponible",
	Zh: "在其他电脑上运行的任务终端暂不可用",
	De: "Das Terminal einer Aufgabe, die auf einem anderen PC läuft, ist noch nicht verfügbar",
	Fr: "Le terminal de la tâche exécutée sur un autre PC n’est pas encore disponible",
}

// NodeNotReadyText is the translated reason a task terminal is refused when its irelay node cannot open it yet.
func NodeNotReadyText(ctx context.Context) string {
	return msgNodeNotReady.T(ctx)
}
