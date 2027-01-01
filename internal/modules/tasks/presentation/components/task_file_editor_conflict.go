package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/core/i18n"
)

// Texts of the conflict notice of the editor. They are shown when the file changed on disk after the editor loaded it.
var (
	msgTaskFileConflict = i18n.Msg{
		En: "The file changed on disk after the editor opened it. Nothing was saved.",
		Es: "El fichero cambió en disco después de abrir el editor. No se ha guardado nada.",
		Zh: "文件在编辑器打开后已在磁盘上被修改。尚未保存任何内容。",
		De: "Die Datei wurde auf dem Datenträger geändert, nachdem der Editor sie geöffnet hat. Es wurde nichts gespeichert.",
		Fr: "Le fichier a été modifié sur le disque après l’ouverture de l’éditeur. Rien n’a été enregistré.",
	}
	msgTaskFileReload    = i18n.Msg{En: "Reload and discard", Es: "Recargar y descartar", Zh: "重新加载并放弃", De: "Neu laden und verwerfen", Fr: "Recharger et abandonner"}
	msgTaskFileOverwrite = i18n.Msg{En: "Overwrite", Es: "Sobrescribir", Zh: "覆盖", De: "Überschreiben", Fr: "Écraser"}
)

// taskFileOOB marks a fragment as an out-of-band swap that morphs the element with the same id, so the editor keeps its
// focus and caret. It is empty for a fragment that is not sent out of band.
func taskFileOOB(oob bool) templ.Attributes {
	if oob {
		return templ.Attributes{"hx-swap-oob": "morph"}
	}
	return nil
}
