package inbound

import (
	"context"
	"errors"

	"iworkflow/internal/core/i18n"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// msgRemoteReadOnly is the refusal of a git change on a task that runs on an irelay node, in the five languages. Saves of
// its files are sent to the node and are not refused.
var msgRemoteReadOnly = i18n.Msg{
	En: "This task runs on an irelay node, so its git changes (staging, committing and discarding) are not available here.",
	Es: "Esta tarea corre en un nodo irelay: aquí no se pueden preparar, confirmar ni descartar sus cambios de git.",
	Zh: "此任务运行在 irelay 节点上，此处无法暂存、提交或放弃其 git 更改。",
	De: "Diese Aufgabe läuft auf einem irelay-Knoten; Git-Änderungen (bereitstellen, committen, verwerfen) sind hier nicht möglich.",
	Fr: "Cette tâche s'exécute sur un nœud irelay : les modifications git (indexer, committer, abandonner) ne sont pas disponibles ici.",
}

// msgRemoteChangesTruncated is the refusal of the changes panel of a task on an irelay node whose changes were cut, in the
// five languages.
var msgRemoteChangesTruncated = i18n.Msg{
	En: "This task's irelay node has too many changes to list them all, so the panel does not show a partial list.",
	Es: "El nodo irelay de esta tarea tiene demasiados cambios para listarlos todos, así que el panel no muestra una lista parcial.",
	Zh: "此任务所在的 irelay 节点变更过多，无法全部列出，因此面板不显示部分列表。",
	De: "Der irelay-Knoten dieser Aufgabe hat zu viele Änderungen, um sie alle aufzulisten; das Panel zeigt daher keine unvollständige Liste.",
	Fr: "Le nœud irelay de cette tâche compte trop de modifications pour toutes les lister : le panneau n’affiche donc pas de liste partielle.",
}

// msgNodeNeedsUpdate is the refusal of a route an irelay node of a task does not serve, because the node is an older build,
// in the five languages.
var msgNodeNeedsUpdate = i18n.Msg{
	En: "This task's irelay node is an older version without this feature: it needs to be updated.",
	Es: "El nodo irelay de esta tarea es una versión anterior sin esta función: necesita actualizarse.",
	Zh: "此任务的 irelay 节点是不包含此功能的旧版本，需要更新。",
	De: "Der irelay-Knoten dieser Aufgabe ist eine ältere Version ohne diese Funktion: Er muss aktualisiert werden.",
	Fr: "Le nœud irelay de cette tâche est une version plus ancienne sans cette fonction : il doit être mis à jour.",
}

// userMessage is the text shown to the user for err. The refusals of a remote task (a change refused on it, and a cut
// change list) are shown in the language of the request; every other error keeps the text its module gives.
func userMessage(ctx context.Context, err error) string {
	switch {
	case errors.Is(err, treeerrors.RemoteReadOnly()):
		return msgRemoteReadOnly.T(ctx)
	case errors.Is(err, treeerrors.RemoteChangesTruncated()):
		return msgRemoteChangesTruncated.T(ctx)
	case errors.Is(err, treeerrors.NodeNeedsUpdate()):
		return msgNodeNeedsUpdate.T(ctx)
	}
	return err.Error()
}
