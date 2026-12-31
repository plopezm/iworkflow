package dto

import (
	"errors"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// Refusals of a start on an irelay node (domain/errors/node_launch.go). The domain keeps their Spanish texts; the page shows
// these translations, as it does for the form refusals.
var (
	msgNodeChatUnsupported = i18n.Msg{
		En: "irelay nodes only run agents in terminal mode: switch the agent to terminal mode or run the task on this PC",
		Es: "los nodos irelay solo ejecutan agentes en modo terminal: cambia el modo del agente a terminal o ejecuta la tarea en este PC",
		Zh: "irelay 节点只运行终端模式的代理：请把代理切换为终端模式，或在本机运行该任务",
		De: "irelay-Knoten führen Agenten nur im Terminalmodus aus: Stelle den Agenten auf Terminal um oder führe die Aufgabe auf diesem PC aus",
		Fr: "les nœuds irelay n’exécutent les agents qu’en mode terminal : passez l’agent en mode terminal ou exécutez la tâche sur ce PC",
	}
	msgNodeImagesUnsupported = i18n.Msg{
		En: "an irelay node cannot take the files attached to the task: remove them or run the task on this PC",
		Es: "en un nodo irelay no se pueden adjuntar archivos a la tarea: quítalos o ejecuta la tarea en este PC",
		Zh: "irelay 节点无法接收任务附带的文件：请移除它们，或在本机运行该任务",
		De: "Ein irelay-Knoten kann die Dateien der Aufgabe nicht übernehmen: Entferne sie oder führe die Aufgabe auf diesem PC aus",
		Fr: "un nœud irelay ne peut pas recevoir les fichiers de la tâche : retirez-les ou exécutez la tâche sur ce PC",
	}
	msgNodeAgentUnsupported = i18n.Msg{
		En: "irelay nodes run only Claude Code, pi and gentle-shell, in terminal mode: choose one of them for this task or run it on this PC",
		Es: "los nodos irelay solo ejecutan Claude Code, pi y gentle-shell en modo terminal: elige uno de ellos para esta tarea o ejecútala en este PC",
		Zh: "irelay 节点只在终端模式下运行 Claude Code、pi 和 gentle-shell：请为此任务选择其中一个，或在本机运行",
		De: "irelay-Knoten führen nur Claude Code, pi und gentle-shell im Terminalmodus aus: Wähle für diese Aufgabe eines davon oder führe sie auf diesem PC aus",
		Fr: "les nœuds irelay n’exécutent que Claude Code, pi et gentle-shell, en mode terminal : choisissez l’un d’eux pour cette tâche ou exécutez-la sur ce PC",
	}
	msgNodeProjectsUnsupported = i18n.Msg{
		En: "tasks with several projects only run on this PC: irelay nodes do not have their folders",
		Es: "las tareas de varios proyectos solo se ejecutan en este PC: los nodos irelay no tienen sus carpetas",
		Zh: "多项目任务只能在本机运行：irelay 节点没有这些文件夹",
		De: "Aufgaben mit mehreren Projekten laufen nur auf diesem PC: irelay-Knoten haben deren Ordner nicht",
		Fr: "les tâches à plusieurs projets ne s’exécutent que sur ce PC : les nœuds irelay n’ont pas leurs dossiers",
	}
	msgNodeRelatedUnsupported = i18n.Msg{
		En: "tasks with related projects only run on this PC: their folders are not on the node",
		Es: "las tareas con proyectos relacionados solo se ejecutan en este PC: sus carpetas no están en el nodo",
		Zh: "带有关联项目的任务只能在本机运行：这些文件夹不在节点上",
		De: "Aufgaben mit verwandten Projekten laufen nur auf diesem PC: deren Ordner liegen nicht auf dem Knoten",
		Fr: "les tâches avec des projets liés ne s’exécutent que sur ce PC : leurs dossiers ne sont pas sur le nœud",
	}
	msgNodeBaseMissing = i18n.Msg{
		En: "the base branch does not exist on this PC or on its remote: check its name, or create it before starting the task",
		Es: "la rama base no existe en este PC ni en su remoto: revisa su nombre o créala antes de iniciar la tarea",
		Zh: "基础分支在本机和其远程上都不存在：请检查名称，或在启动任务前创建它",
		De: "Die Basis-Branch existiert weder auf diesem PC noch auf ihrem Remote: prüfe den Namen oder lege sie an, bevor du die Aufgabe startest",
		Fr: "la branche de base n’existe ni sur ce PC ni sur son distant : vérifiez son nom ou créez-la avant de démarrer la tâche",
	}
	msgNodeBaseRefreshFailed = i18n.Msg{
		En: "could not refresh the base from its remote: it did not answer, timed out or refused access. Try again",
		Es: "no se pudo actualizar la base desde su remoto: no respondió, agotó el tiempo o rechazó el acceso. Vuelve a intentarlo",
		Zh: "无法从其远程更新基础分支：远程没有响应、超时或拒绝访问。请稍后重试",
		De: "Die Basis konnte nicht von ihrem Remote aktualisiert werden: Er hat nicht geantwortet, das Zeitlimit wurde überschritten oder der Zugriff verweigert. Versuche es erneut",
		Fr: "impossible de mettre à jour la base depuis son distant : il n’a pas répondu, a dépassé le délai ou refusé l’accès. Réessayez",
	}
	msgNodeResultNotSynced = i18n.Msg{
		En: "the result of the task is not synced to this PC yet: try again when its node is online",
		Es: "el resultado de la tarea todavía no está sincronizado en este PC",
		Zh: "任务的结果尚未同步到本机：请等节点恢复在线后重试",
		De: "Das Ergebnis der Aufgabe ist noch nicht auf diesen PC synchronisiert: Versuche es erneut, sobald der Knoten online ist",
		Fr: "le résultat de la tâche n’est pas encore synchronisé sur ce PC : réessayez quand son nœud est en ligne",
	}
	msgNodeBaseNotSendable = i18n.Msg{
		En: "this PC cannot send the base of the task to its node",
		Es: "este PC no puede enviar la base al nodo",
		Zh: "本机无法把任务的基础分支发送到节点",
		De: "Dieser PC kann die Basis der Aufgabe nicht an ihren Knoten senden",
		Fr: "ce PC ne peut pas envoyer la base de la tâche à son nœud",
	}
	// msgNodeProgramMissing is the refusal of an agent whose program the node does not have.
	msgNodeProgramMissing = i18n.Msg{
		En: "the irelay node does not have this agent installed (its program is not on the node's PATH and it has no --agent-bin override): install it on the node or choose another agent",
		Es: "el nodo irelay no tiene instalado este agente (su programa no está en el PATH del nodo ni tiene una ruta --agent-bin): instálalo en el nodo o elige otro agente",
		Zh: "irelay 节点上未安装此代理（其程序不在节点的 PATH 中，也没有 --agent-bin 覆盖）：请在节点上安装，或选择其他代理",
		De: "Auf dem irelay-Knoten ist dieser Agent nicht installiert (sein Programm liegt nicht im PATH des Knotens und hat keine --agent-bin-Angabe): installiere ihn auf dem Knoten oder wähle einen anderen Agenten",
		Fr: "ce nœud irelay n’a pas cet agent installé (son programme n’est pas dans le PATH du nœud et n’a pas de --agent-bin) : installez-le sur le nœud ou choisissez un autre agent",
	}
	// msgNodeProgramsUnknown is the refusal of an agent on a node that predates the capability route.
	msgNodeProgramsUnknown = i18n.Msg{
		En: "this irelay node is older and does not say which agents it runs: update irelay on the node, or run the task on this PC",
		Es: "este nodo irelay es anterior y no informa de qué agentes ejecuta: actualiza irelay en el nodo o ejecuta la tarea en este PC",
		Zh: "此 irelay 节点版本较旧，不报告其可运行的代理：请在节点上更新 irelay，或在本机运行该任务",
		De: "Dieser irelay-Knoten ist älter und meldet nicht, welche Agenten er ausführt: aktualisiere irelay auf dem Knoten oder führe die Aufgabe auf diesem PC aus",
		Fr: "ce nœud irelay est plus ancien et ne dit pas quels agents il exécute : mettez irelay à jour sur le nœud ou exécutez la tâche sur ce PC",
	}
	// msgNodeNotReady is the generic refusal of a step that needs an irelay node which cannot serve it now: the node is
	// unreachable, or the step is not served by nodes yet.
	msgNodeNotReady = i18n.Msg{
		En: "this step cannot run on the other PC right now: check that its irelay node is running, then try again",
		Es: "este paso no se puede ejecutar ahora en el otro PC: comprueba que su nodo irelay está en marcha y vuelve a intentarlo",
		Zh: "此步骤目前无法在另一台 PC 上执行：请检查其 irelay 节点是否正在运行，然后重试",
		De: "Dieser Schritt kann auf dem anderen PC gerade nicht ausgeführt werden: Prüfe, ob sein irelay-Knoten läuft, und versuche es erneut",
		Fr: "cette étape ne peut pas s’exécuter sur l’autre PC pour le moment : vérifiez que son nœud irelay tourne, puis réessayez",
	}
)

// NodeLaunchRefusal is the translated refusal of a start on an irelay node, or nil when err is not one of those
// refusals. It matches the wrapped errors too, so a caller that adds its own context keeps the translation.
func NodeLaunchRefusal(err error) *FormError {
	msg, ok := nodeLaunchMessage(err)
	if !ok {
		return nil
	}
	return formErr(msg, nil)
}

// ReplacesNodeCause reports whether the refusal NodeLaunchRefusal gives for err is the generic not-ready text. That text
// does not say why the node is not ready, so the cause is only in the error: the caller logs it there. The specific
// refusals say their cause and are not reported.
func ReplacesNodeCause(err error) bool {
	msg, ok := nodeLaunchMessage(err)
	return ok && msg == msgNodeNotReady
}

// nodeLaunchMessage is the translation of the refusal err matches, and false when it matches none.
func nodeLaunchMessage(err error) (i18n.Msg, bool) {
	switch {
	case err == nil:
		return i18n.Msg{}, false
	case errors.Is(err, werrors.NodeChatUnsupported()):
		return msgNodeChatUnsupported, true
	case errors.Is(err, werrors.NodeImagesUnsupported()):
		return msgNodeImagesUnsupported, true
	case errors.Is(err, werrors.NodeAgentUnsupported()):
		return msgNodeAgentUnsupported, true
	case errors.Is(err, werrors.NodeProjectsUnsupported()):
		return msgNodeProjectsUnsupported, true
	case errors.Is(err, werrors.NodeRelatedUnsupported()):
		return msgNodeRelatedUnsupported, true
	case errors.Is(err, werrors.NodeBaseRefreshFailed("")):
		return msgNodeBaseRefreshFailed, true
	case errors.Is(err, outbound.ErrNodeBaseMissing):
		return msgNodeBaseMissing, true
	case errors.Is(err, werrors.NodeResultNotSynced()):
		return msgNodeResultNotSynced, true
	case errors.Is(err, werrors.NodeBaseNotSendable()):
		return msgNodeBaseNotSendable, true
	case errors.Is(err, werrors.NodeProgramMissing("")):
		return msgNodeProgramMissing, true
	case errors.Is(err, werrors.NodeProgramsUnknown()):
		return msgNodeProgramsUnknown, true
	case errors.Is(err, werrors.ErrNodeNotReady):
		// After the specific refusals: a node that is not ready for a step, and no other reason to show.
		return msgNodeNotReady, true
	}
	return i18n.Msg{}, false
}
