package components

import (
	"context"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Texts of the search window of a running task. The window is opened by double Shift or by its magnifier button.
var (
	msgTaskSearchOpen = i18n.Msg{
		En: "Search",
		Es: "Buscar",
		Zh: "搜索",
		De: "Suchen",
		Fr: "Rechercher",
	}
	msgTaskSearchTitle = i18n.Msg{
		En: "Search in the task",
		Es: "Buscar en la tarea",
		Zh: "在任务中搜索",
		De: "In der Aufgabe suchen",
		Fr: "Rechercher dans la tâche",
	}
	msgTaskSearchCategory = i18n.Msg{
		En: "Category",
		Es: "Categoría",
		Zh: "类别",
		De: "Kategorie",
		Fr: "Catégorie",
	}
	msgTaskSearchInput = i18n.Msg{
		En: "Search files, content, symbols or actions",
		Es: "Buscar ficheros, contenido, símbolos o acciones",
		Zh: "搜索文件、内容、符号或操作",
		De: "Dateien, Inhalt, Symbole oder Aktionen suchen",
		Fr: "Rechercher des fichiers, du contenu, des symboles ou des actions",
	}
	msgTaskSearchPlaceholder = i18n.Msg{
		En: "Search…",
		Es: "Buscar…",
		Zh: "搜索…",
		De: "Suchen…",
		Fr: "Rechercher…",
	}
	msgTaskSearchHint = i18n.Msg{
		En: "Type to search files, content, symbols and actions.",
		Es: "Escribe para buscar ficheros, contenido, símbolos y acciones.",
		Zh: "输入以搜索文件、内容、符号和操作。",
		De: "Tippen, um Dateien, Inhalt, Symbole und Aktionen zu suchen.",
		Fr: "Saisissez pour rechercher des fichiers, du contenu, des symboles et des actions.",
	}
	msgTaskSearchEmpty = i18n.Msg{
		En: "No results. Try fewer letters or change the category.",
		Es: "Sin resultados. Prueba con menos letras o cambia de categoría.",
		Zh: "没有结果。请尝试更少的字母或更换类别。",
		De: "Keine Ergebnisse. Versuche weniger Buchstaben oder wechsle die Kategorie.",
		Fr: "Aucun résultat. Essayez moins de lettres ou changez de catégorie.",
	}
	msgTaskSearchResults = i18n.Msg{
		En: "Results",
		Es: "Resultados",
		Zh: "结果",
		De: "Ergebnisse",
		Fr: "Résultats",
	}
	msgTaskSearchPreview = i18n.Msg{
		En: "Preview",
		Es: "Vista previa",
		Zh: "预览",
		De: "Vorschau",
		Fr: "Aperçu",
	}
	msgTaskSearchPreviewHint = i18n.Msg{
		En: "Choose a result to see its context.",
		Es: "Elige un resultado para ver su contexto.",
		Zh: "选择一个结果以查看上下文。",
		De: "Wähle ein Ergebnis, um den Kontext zu sehen.",
		Fr: "Choisissez un résultat pour voir son contexte.",
	}
	msgTaskSearchClose = i18n.Msg{
		En: "Close",
		Es: "Cerrar",
		Zh: "关闭",
		De: "Schließen",
		Fr: "Fermer",
	}
	msgTaskSearchKeyMove = i18n.Msg{
		En: "choose",
		Es: "elegir",
		Zh: "选择",
		De: "wählen",
		Fr: "choisir",
	}
	msgTaskSearchKeyOpen = i18n.Msg{
		En: "open",
		Es: "abrir",
		Zh: "打开",
		De: "öffnen",
		Fr: "ouvrir",
	}
	msgTaskSearchKeyCategory = i18n.Msg{
		En: "category",
		Es: "categoría",
		Zh: "类别",
		De: "Kategorie",
		Fr: "catégorie",
	}
	msgTaskSearchKeyEscape = i18n.Msg{
		En: "close",
		Es: "cerrar",
		Zh: "关闭",
		De: "schließen",
		Fr: "fermer",
	}
	msgTaskSearchNoticeIndexing = i18n.Msg{
		En: "indexing: results may be incomplete",
		Es: "indexando: los resultados pueden estar incompletos",
		Zh: "正在索引：结果可能不完整",
		De: "wird indexiert: Ergebnisse können unvollständig sein",
		Fr: "indexation en cours : les résultats peuvent être incomplets",
	}
	msgTaskSearchNoticeOffline = i18n.Msg{
		En: "node offline: no results from this project",
		Es: "nodo remoto sin conexión: sin resultados de este proyecto",
		Zh: "节点离线：此项目没有结果",
		De: "Knoten offline: keine Ergebnisse aus diesem Projekt",
		Fr: "nœud hors ligne : aucun résultat de ce projet",
	}
	msgTaskSearchNoticeNeedsUpdate = i18n.Msg{
		En: "the node is an older build and needs an update",
		Es: "el nodo es una versión anterior y necesita actualizarse",
		Zh: "节点是旧版本，需要更新",
		De: "der Knoten ist eine ältere Version und muss aktualisiert werden",
		Fr: "le nœud est une version antérieure et doit être mis à jour",
	}
	msgTaskSearchNoticeTimedOut = i18n.Msg{
		En: "no answer in time: partial results",
		Es: "sin respuesta a tiempo: resultados parciales",
		Zh: "未及时响应：部分结果",
		De: "keine rechtzeitige Antwort: teilweise Ergebnisse",
		Fr: "pas de réponse à temps : résultats partiels",
	}
	msgTaskSearchNoticeTruncated = i18n.Msg{
		En: "partial results: only the first matches are shown",
		Es: "resultados parciales: solo se muestran las primeras coincidencias",
		Zh: "部分结果：仅显示前面的匹配",
		De: "Teilergebnisse: nur die ersten Treffer werden angezeigt",
		Fr: "résultats partiels : seules les premières correspondances sont affichées",
	}
	msgTaskSearchNoticeFailed = i18n.Msg{
		En: "this project could not be searched",
		Es: "no se pudo buscar en este proyecto",
		Zh: "无法搜索此项目",
		De: "in diesem Projekt konnte nicht gesucht werden",
		Fr: "ce projet n’a pas pu être recherché",
	}
	msgTaskSearchCategoryAll = i18n.Msg{
		En: "All",
		Es: "Todo",
		Zh: "全部",
		De: "Alle",
		Fr: "Tout",
	}
	msgTaskSearchCategoryFiles = i18n.Msg{
		En: "Files",
		Es: "Ficheros",
		Zh: "文件",
		De: "Dateien",
		Fr: "Fichiers",
	}
	msgTaskSearchCategoryContent = i18n.Msg{
		En: "Content",
		Es: "Contenido",
		Zh: "内容",
		De: "Inhalt",
		Fr: "Contenu",
	}
	msgTaskSearchCategorySymbols = i18n.Msg{
		En: "Symbols",
		Es: "Símbolos",
		Zh: "符号",
		De: "Symbole",
		Fr: "Symboles",
	}
	msgTaskSearchCategoryActions = i18n.Msg{
		En: "Actions",
		Es: "Acciones",
		Zh: "操作",
		De: "Aktionen",
		Fr: "Actions",
	}
)

// taskSearchCategoryLabel is the name of a filter in the request language.
func taskSearchCategoryLabel(ctx context.Context, category state.SearchCategory) string {
	switch category {
	case state.SearchFiles:
		return msgTaskSearchCategoryFiles.T(ctx)
	case state.SearchContent:
		return msgTaskSearchCategoryContent.T(ctx)
	case state.SearchSymbols:
		return msgTaskSearchCategorySymbols.T(ctx)
	case state.SearchActions:
		return msgTaskSearchCategoryActions.T(ctx)
	}
	return msgTaskSearchCategoryAll.T(ctx)
}

// taskSearchNoticeText is the text of one state of a project, in the request language.
func taskSearchNoticeText(ctx context.Context, status state.SearchStatus) string {
	switch status {
	case state.SearchNoticeIndexing:
		return msgTaskSearchNoticeIndexing.T(ctx)
	case state.SearchNoticeOffline:
		return msgTaskSearchNoticeOffline.T(ctx)
	case state.SearchNoticeNeedsUpdate:
		return msgTaskSearchNoticeNeedsUpdate.T(ctx)
	case state.SearchNoticeTimedOut:
		return msgTaskSearchNoticeTimedOut.T(ctx)
	case state.SearchNoticeTruncated:
		return msgTaskSearchNoticeTruncated.T(ctx)
	}
	return msgTaskSearchNoticeFailed.T(ctx)
}
