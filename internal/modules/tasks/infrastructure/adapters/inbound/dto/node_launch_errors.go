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
		En: "an irelay node cannot take the images attached to the task: remove them or run the task on this PC",
		Es: "en un nodo irelay no se pueden adjuntar imágenes a la tarea: quítalas o ejecuta la tarea en este PC",
		Zh: "irelay 节点无法接收任务附带的图片：请移除它们，或在本机运行该任务",
		De: "Ein irelay-Knoten kann die Bilder der Aufgabe nicht übernehmen: Entferne sie oder führe die Aufgabe auf diesem PC aus",
		Fr: "un nœud irelay ne peut pas recevoir les images de la tâche : retirez-les ou exécutez la tâche sur ce PC",
	}
	msgNodeAgentUnsupported = i18n.Msg{
		En: "irelay nodes only run Claude Code, in terminal mode: choose Claude Code for this task or run it on this PC",
		Es: "los nodos irelay solo ejecutan Claude Code en modo terminal: elige Claude Code para esta tarea o ejecútala en este PC",
		Zh: "irelay 节点只在终端模式下运行 Claude Code：请为此任务选择 Claude Code，或在本机运行",
		De: "irelay-Knoten führen nur Claude Code im Terminalmodus aus: Wähle für diese Aufgabe Claude Code oder führe sie auf diesem PC aus",
		Fr: "les nœuds irelay n’exécutent que Claude Code, en mode terminal : choisissez Claude Code pour cette tâche ou exécutez-la sur ce PC",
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
)

// NodeLaunchRefusal is the translated refusal of a start on an irelay node, or nil when err is not one of those
// refusals. It matches the wrapped errors too, so a caller that adds its own context keeps the translation.
func NodeLaunchRefusal(err error) *FormError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, werrors.NodeChatUnsupported()):
		return formErr(msgNodeChatUnsupported, nil)
	case errors.Is(err, werrors.NodeImagesUnsupported()):
		return formErr(msgNodeImagesUnsupported, nil)
	case errors.Is(err, werrors.NodeAgentUnsupported()):
		return formErr(msgNodeAgentUnsupported, nil)
	case errors.Is(err, werrors.NodeProjectsUnsupported()):
		return formErr(msgNodeProjectsUnsupported, nil)
	case errors.Is(err, werrors.NodeRelatedUnsupported()):
		return formErr(msgNodeRelatedUnsupported, nil)
	case errors.Is(err, werrors.NodeBaseRefreshFailed("")):
		return formErr(msgNodeBaseRefreshFailed, nil)
	case errors.Is(err, outbound.ErrNodeBaseMissing):
		return formErr(msgNodeBaseMissing, nil)
	}
	return nil
}
