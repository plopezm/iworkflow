package components

import "iworkflow/internal/core/i18n"

// Texts of the editable projects of the create page. Each one has the languages the related projects texts have.
var (
	msgEditableProjects     = i18n.Msg{En: "Additional projects", Es: "Proyectos adicionales", Zh: "附加项目", De: "Zusätzliche Projekte", Fr: "Projets supplémentaires"}
	msgEditableProjectsHint = i18n.Msg{En: "The agent edits them too, each in its own folder on its own branch. The workspace above is the task's main project.", Es: "El agente también los edita, cada uno en su carpeta y en su propia rama. El espacio de trabajo de arriba es el proyecto principal de la tarea.", Zh: "智能体也会编辑这些项目，每个项目都位于自己的文件夹和分支中。上方选择的工作区是任务的主项目。", De: "Der Agent bearbeitet sie ebenfalls, jeweils in einem eigenen Ordner auf einem eigenen Branch. Der oben gewählte Arbeitsbereich ist das Hauptprojekt der Aufgabe.", Fr: "L’agent les modifie aussi, chacun dans son propre dossier et sur sa propre branche. L’espace de travail choisi ci-dessus est le projet principal de la tâche."}
)
