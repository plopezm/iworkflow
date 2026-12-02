package components

import "iworkflow/internal/core/i18n"

// Texts of the project block of the create page: the primary card, the picker that adds projects and the rows of the
// chosen ones. Each one has the languages the related projects texts have.
var (
	msgPrimaryProject    = i18n.Msg{En: "Main project", Es: "Proyecto principal", Zh: "主项目", De: "Hauptprojekt", Fr: "Projet principal"}
	msgBaseBranchOf      = i18n.Msg{En: "Base branch of {name}", Es: "Rama base de {name}", Zh: "{name} 的基础分支", De: "Basis-Branch von {name}", Fr: "Branche de base de {name}"}
	msgAddProjects       = i18n.Msg{En: "Add projects", Es: "Añadir proyectos", Zh: "添加项目", De: "Projekte hinzufügen", Fr: "Ajouter des projets"}
	msgReadOnlyMode      = i18n.Msg{En: "Read only", Es: "Solo lectura", Zh: "只读", De: "Nur Lesen", Fr: "Lecture seule"}
	msgEditMode          = i18n.Msg{En: "Edit", Es: "Editar", Zh: "编辑", De: "Bearbeiten", Fr: "Modifier"}
	msgRemoveProject     = i18n.Msg{En: "Remove", Es: "Quitar", Zh: "移除", De: "Entfernen", Fr: "Retirer"}
	msgRemoveProjectOf   = i18n.Msg{En: "Remove {name}", Es: "Quitar {name}", Zh: "移除 {name}", De: "{name} entfernen", Fr: "Retirer {name}"}
	msgProjectPickerHint = i18n.Msg{En: "Read only: the agent reads it, and @ completes its files. Edit: the agent also changes it, in its own folder and on its own branch.", Es: "Solo lectura: el agente lo lee y @ completa sus ficheros. Editar: el agente también lo modifica, en su propia carpeta y en su propia rama.", Zh: "只读：智能体可以读取它，输入 @ 时补全其文件。编辑：智能体还会修改它，位于其自己的文件夹和分支中。", De: "Nur Lesen: Der Agent liest es, und @ vervollständigt seine Dateien. Bearbeiten: Der Agent ändert es außerdem, in seinem eigenen Ordner und auf seinem eigenen Branch.", Fr: "Lecture seule : l’agent le lit, et @ complète ses fichiers. Modifier : l’agent le modifie aussi, dans son propre dossier et sur sa propre branche."}
)
