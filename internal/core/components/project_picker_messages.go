package components

import "iworkflow/internal/core/i18n"

// Texts of the project picker, shared by every form that adds projects to a task.
var (
	msgAddProjects        = i18n.Msg{En: "Add projects", Es: "Añadir proyectos", Zh: "添加项目", De: "Projekte hinzufügen", Fr: "Ajouter des projets"}
	msgReadOnlyMode       = i18n.Msg{En: "Read only", Es: "Solo lectura", Zh: "只读", De: "Nur Lesen", Fr: "Lecture seule"}
	msgEditMode           = i18n.Msg{En: "Edit", Es: "Editar", Zh: "编辑", De: "Bearbeiten", Fr: "Modifier"}
	msgRemoveProject      = i18n.Msg{En: "Remove", Es: "Quitar", Zh: "移除", De: "Entfernen", Fr: "Retirer"}
	msgRemoveProjectOf    = i18n.Msg{En: "Remove {name}", Es: "Quitar {name}", Zh: "移除 {name}", De: "{name} entfernen", Fr: "Retirer {name}"}
	msgFilterProjects     = i18n.Msg{En: "Filter projects", Es: "Filtrar proyectos", Zh: "筛选项目", De: "Projekte filtern", Fr: "Filtrer les projets"}
	msgNoProjects         = i18n.Msg{En: "No project matches.", Es: "Ningún proyecto coincide.", Zh: "没有匹配的项目。", De: "Kein Projekt passt.", Fr: "Aucun projet ne correspond."}
	msgDone               = i18n.Msg{En: "Done", Es: "Hecho", Zh: "完成", De: "Fertig", Fr: "Terminé"}
	msgLoadingBranches    = i18n.Msg{En: "Loading branches…", Es: "Cargando ramas…", Zh: "正在加载分支…", De: "Branches werden geladen…", Fr: "Chargement des branches…"}
	msgBranchesFailed     = i18n.Msg{En: "Could not load the branches", Es: "No se pudieron cargar las ramas", Zh: "无法加载分支", De: "Branches konnten nicht geladen werden", Fr: "Impossible de charger les branches"}
	msgBranchesFailedHint = i18n.Msg{En: "The request failed or took too long. Until the branches load, the workspace's own branch is used as the base.", Es: "La petición falló o tardó demasiado. Mientras no carguen las ramas, se usa como base la rama del propio workspace.", Zh: "请求失败或耗时过长。分支加载之前，将使用工作区自身的分支作为基础。", De: "Die Anfrage ist fehlgeschlagen oder dauerte zu lange. Bis die Branches geladen sind, wird der Branch des Workspaces als Basis verwendet.", Fr: "La requête a échoué ou a pris trop de temps. Tant que les branches ne sont pas chargées, la branche du workspace sert de base."}
	msgRetry              = i18n.Msg{En: "Retry", Es: "Reintentar", Zh: "重试", De: "Erneut versuchen", Fr: "Réessayer"}
	msgProjectPickerHint  = i18n.Msg{En: "Read only: the agent reads it, and @ completes its files. Edit: the agent also changes it, in its own folder and on its own branch.", Es: "Solo lectura: el agente lo lee y @ completa sus ficheros. Editar: el agente también lo modifica, en su propia carpeta y en su propia rama.", Zh: "只读：智能体可以读取它，输入 @ 时补全其文件。编辑：智能体还会修改它，位于其自己的文件夹和分支中。", De: "Nur Lesen: Der Agent liest es, und @ vervollständigt seine Dateien. Bearbeiten: Der Agent ändert es außerdem, in seinem eigenen Ordner und auf seinem eigenen Branch.", Fr: "Lecture seule : l’agent le lit, et @ complète ses fichiers. Modifier : l’agent le modifie aussi, dans son propre dossier et sur sa propre branche."}
)
