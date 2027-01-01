package components

import (
	"context"
	"encoding/json"

	"iworkflow/internal/core/i18n"
)

// User-facing texts of the code navigation of the file editor (web/static/js/code_navigation.js). The script reads them from
// data-code-nav-labels, as JSON, under the keys of CodeNavLabels: the keys are its contract.
var (
	msgNavGroup        = i18n.Msg{En: "Code navigation", Es: "Navegación de código", Zh: "代码导航", De: "Codenavigation", Fr: "Navigation dans le code"}
	msgNavBack         = i18n.Msg{En: "Back", Es: "Atrás", Zh: "后退", De: "Zurück", Fr: "Retour"}
	msgNavForward      = i18n.Msg{En: "Forward", Es: "Adelante", Zh: "前进", De: "Vor", Fr: "Suivant"}
	msgNavDefinition   = i18n.Msg{En: "Go to definition", Es: "Ir a la definición", Zh: "转到定义", De: "Zur Definition", Fr: "Aller à la définition"}
	msgNavReferences   = i18n.Msg{En: "Find references", Es: "Buscar referencias", Zh: "查找引用", De: "Verweise suchen", Fr: "Rechercher les références"}
	msgNavLoading      = i18n.Msg{En: "Searching…", Es: "Buscando…", Zh: "搜索中…", De: "Suche…", Fr: "Recherche…"}
	msgNavNoWord       = i18n.Msg{En: "Put the cursor on a name first.", Es: "Sitúa el cursor sobre un nombre.", Zh: "请先把光标放在一个名称上。", De: "Setze den Cursor zuerst auf einen Namen.", Fr: "Placez d'abord le curseur sur un nom."}
	msgNavNoDefinition = i18n.Msg{En: "No definition of «{name}» was found.", Es: "No se encontró ninguna definición de «{name}».", Zh: "未找到 «{name}» 的定义。", De: "Keine Definition von «{name}» gefunden.", Fr: "Aucune définition de «{name}» trouvée."}
	msgNavNoReferences = i18n.Msg{En: "No references to «{name}» were found.", Es: "No hay referencias a «{name}».", Zh: "未找到 «{name}» 的引用。", De: "Keine Verweise auf «{name}» gefunden.", Fr: "Aucune référence à «{name}» trouvée."}
	msgNavSaveFirst    = i18n.Msg{En: "Save the file first: the import is read from the saved file.", Es: "Guarda el fichero antes: el import se lee del fichero guardado.", Zh: "请先保存文件：导入从已保存的文件中读取。", De: "Speichere die Datei zuerst: Der Import wird aus der gespeicherten Datei gelesen.", Fr: "Enregistrez d'abord le fichier : l'import est lu dans le fichier enregistré."}
	msgNavOpenImport   = i18n.Msg{En: "Open the import", Es: "Abrir el import", Zh: "打开导入", De: "Import öffnen", Fr: "Ouvrir l'import"}
	msgNavNoImport     = i18n.Msg{En: "This import does not name a file of the project.", Es: "Este import no nombra ningún fichero del proyecto (dependencia externa).", Zh: "此导入不指向项目中的文件。", De: "Dieser Import verweist auf keine Datei des Projekts.", Fr: "Cet import ne désigne aucun fichier du projet."}
	msgNavFailed       = i18n.Msg{En: "Code navigation could not be completed.", Es: "La navegación de código no pudo completarse.", Zh: "代码导航无法完成。", De: "Die Codenavigation konnte nicht abgeschlossen werden.", Fr: "La navigation dans le code n'a pas pu aboutir."}
	msgNavNetwork      = i18n.Msg{En: "The server could not be reached.", Es: "No se pudo contactar con el servidor.", Zh: "无法连接服务器。", De: "Der Server ist nicht erreichbar.", Fr: "Le serveur est injoignable."}
	msgNavTruncated    = i18n.Msg{En: "Only the first results are shown.", Es: "Solo se muestran los primeros resultados.", Zh: "仅显示前几个结果。", De: "Es werden nur die ersten Ergebnisse angezeigt.", Fr: "Seuls les premiers résultats sont affichés."}
	msgNavClose        = i18n.Msg{En: "Close", Es: "Cerrar", Zh: "关闭", De: "Schließen", Fr: "Fermer"}
	msgNavTitleDefs    = i18n.Msg{En: "Definitions of {name}", Es: "Definiciones de {name}", Zh: "«{name}» 的定义", De: "Definitionen von {name}", Fr: "Définitions de {name}"}
	msgNavTitleRefs    = i18n.Msg{En: "References to {name} ({count})", Es: "Referencias a {name} ({count})", Zh: "«{name}» 的引用（{count}）", De: "Verweise auf {name} ({count})", Fr: "Références à {name} ({count})"}
	msgNavTitleImport  = i18n.Msg{En: "Import", Es: "Import", Zh: "导入", De: "Import", Fr: "Import"}
	msgNavTitleMenu    = i18n.Msg{En: "Navigation", Es: "Navegación", Zh: "导航", De: "Navigation", Fr: "Navigation"}
)

// CodeNavLabels is the text of the navigation of an editor or of a diff, as JSON for data-code-nav-labels. The script fills in
// the {name} and the {count} of the titles and the messages.
func CodeNavLabels(ctx context.Context) string {
	labels := map[string]string{
		"definition":       msgNavDefinition.T(ctx),
		"references":       msgNavReferences.T(ctx),
		"back":             msgNavBack.T(ctx),
		"forward":          msgNavForward.T(ctx),
		"loading":          msgNavLoading.T(ctx),
		"noWord":           msgNavNoWord.T(ctx),
		"noDefinition":     msgNavNoDefinition.T(ctx),
		"noReferences":     msgNavNoReferences.T(ctx),
		"noImport":         msgNavNoImport.T(ctx),
		"saveFirst":        msgNavSaveFirst.T(ctx),
		"openImport":       msgNavOpenImport.T(ctx),
		"failed":           msgNavFailed.T(ctx),
		"network":          msgNavNetwork.T(ctx),
		"truncated":        msgNavTruncated.T(ctx),
		"close":            msgNavClose.T(ctx),
		"titleDefinitions": msgNavTitleDefs.T(ctx),
		"titleReferences":  msgNavTitleRefs.T(ctx),
		"titleImport":      msgNavTitleImport.T(ctx),
		"titleMenu":        msgNavTitleMenu.T(ctx),
	}
	raw, err := json.Marshal(labels)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
