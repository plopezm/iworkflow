package components

import (
	"iworkflow/internal/core/i18n"
)

// Texts of the file panel of a running task. The panel builds its tabs in the browser, so these reach it as attributes
// and as text of the markup, and nothing is sent back to the server.
var (
	msgTaskFilesResize  = i18n.Msg{En: "Resize the file panel", Es: "Cambiar el ancho del panel de ficheros", Zh: "调整文件面板的宽度", De: "Breite des Dateibereichs ändern", Fr: "Redimensionner le panneau des fichiers"}
	msgTaskFilesBack    = i18n.Msg{En: "Back", Es: "Volver", Zh: "返回", De: "Zurück", Fr: "Retour"}
	msgTaskFilesReopen  = i18n.Msg{En: "Files", Es: "Ficheros", Zh: "文件", De: "Dateien", Fr: "Fichiers"}
	msgTaskFilesClose   = i18n.Msg{En: "Close tab", Es: "Cerrar pestaña", Zh: "关闭标签", De: "Tab schließen", Fr: "Fermer l’onglet"}
	msgTaskFilesDirty   = i18n.Msg{En: "Unsaved changes", Es: "Cambios sin guardar", Zh: "未保存的更改", De: "Nicht gespeicherte Änderungen", Fr: "Modifications non enregistrées"}
	msgTaskFilesConfirm = i18n.Msg{
		En: "This file has unsaved changes. Close the tab and discard them?",
		Es: "Este fichero tiene cambios sin guardar. ¿Cerrar la pestaña y descartarlos?",
		Zh: "此文件有未保存的更改。关闭标签并放弃这些更改？",
		De: "Diese Datei hat nicht gespeicherte Änderungen. Tab schließen und verwerfen?",
		Fr: "Ce fichier a des modifications non enregistrées. Fermer l’onglet et les abandonner ?",
	}
)
