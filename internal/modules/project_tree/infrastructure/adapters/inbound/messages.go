package inbound

import (
	"context"
	"errors"

	"iworkflow/internal/core/i18n"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// msgRemoteReadOnly is the refusal of a change on a task that runs on an irelay node, in the five languages.
var msgRemoteReadOnly = i18n.Msg{
	En: "This task runs on an irelay node, so only the agent on that node changes its files. Editing, staging, committing and discarding are not available here.",
	Es: "Esta tarea corre en un nodo irelay: sus ficheros solo los cambia el agente de ese nodo. Aquí no se pueden editar, preparar, confirmar ni descartar cambios.",
	Zh: "此任务运行在 irelay 节点上，其文件只能由该节点上的代理修改。此处无法编辑、暂存、提交或放弃更改。",
	De: "Diese Aufgabe läuft auf einem irelay-Knoten, daher ändert nur der Agent auf diesem Knoten ihre Dateien. Bearbeiten, Bereitstellen, Committen und Verwerfen sind hier nicht möglich.",
	Fr: "Cette tâche s'exécute sur un nœud irelay : seul l'agent de ce nœud modifie ses fichiers. Modifier, indexer, committer et abandonner ne sont pas disponibles ici.",
}

// userMessage is the text shown to the user for err. The refusal of a change on a remote task is shown in the language
// of the request; every other error keeps the text its module gives.
func userMessage(ctx context.Context, err error) string {
	if errors.Is(err, treeerrors.RemoteReadOnly()) {
		return msgRemoteReadOnly.T(ctx)
	}
	return err.Error()
}
