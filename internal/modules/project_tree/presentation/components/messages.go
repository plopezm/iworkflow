package components

import "iworkflow/internal/core/i18n"

// The texts below copy the Rust Msg constants of the project_tree presentation, in the same five
// languages.

var (
	msgEmptyFolder = i18n.Msg{En: "Empty folder.", Es: "Carpeta vacía.", Zh: "文件夹为空。", De: "Leerer Ordner.", Fr: "Dossier vide."}
	msgReload      = i18n.Msg{En: "Reload", Es: "Recargar", Zh: "重新加载", De: "Neu laden", Fr: "Recharger"}

	msgNoContentMatches = i18n.Msg{En: "No file contains that text.", Es: "Ningún fichero contiene ese texto.", Zh: "没有文件包含该文本。", De: "Keine Datei enthält diesen Text.", Fr: "Aucun fichier ne contient ce texte."}
	msgContentFiles     = i18n.Msg{En: "files", Es: "ficheros", Zh: "个文件", De: "Dateien", Fr: "fichiers"}
	msgContentTruncated = i18n.Msg{En: "Showing the first files only; refine the search.", Es: "Solo se muestran los primeros ficheros; afina la búsqueda.", Zh: "仅显示前几个文件；请缩小搜索范围。", De: "Nur die ersten Dateien werden angezeigt; Suche eingrenzen.", Fr: "Seuls les premiers fichiers sont affichés ; affinez la recherche."}
	msgShowMatches      = i18n.Msg{En: "Show matches", Es: "Mostrar coincidencias", Zh: "显示匹配项", De: "Treffer anzeigen", Fr: "Afficher les occurrences"}

	msgGitChanges     = i18n.Msg{En: "Changes", Es: "Cambios", Zh: "更改", De: "Änderungen", Fr: "Modifications"}
	msgStaged         = i18n.Msg{En: "Staged", Es: "Con stage", Zh: "已暂存", De: "Bereitgestellt", Fr: "Indexées"}
	msgUntrackedFiles = i18n.Msg{En: "Untracked files", Es: "Archivos sin seguimiento", Zh: "未跟踪的文件", De: "Nicht verfolgte Dateien", Fr: "Fichiers non suivis"}
	msgStageAll       = i18n.Msg{En: "Stage all", Es: "Hacer stage de todo", Zh: "全部暂存", De: "Alles bereitstellen", Fr: "Tout indexer"}
	msgUnstageAll     = i18n.Msg{En: "Unstage all", Es: "Quitar todo del stage", Zh: "全部取消暂存", De: "Alle entfernen", Fr: "Tout désindexer"}
	msgStageFile      = i18n.Msg{En: "Stage", Es: "Hacer stage de", Zh: "暂存", De: "Bereitstellen:", Fr: "Indexer"}
	msgUnstageFile    = i18n.Msg{En: "Unstage", Es: "Quitar del stage", Zh: "取消暂存", De: "Entfernen:", Fr: "Désindexer"}
	msgDiscardAll     = i18n.Msg{En: "Discard all", Es: "Descartar todo", Zh: "全部放弃", De: "Alle verwerfen", Fr: "Tout abandonner"}
	msgDiscardFile    = i18n.Msg{En: "Discard changes", Es: "Descartar cambios de", Zh: "放弃更改", De: "Änderungen verwerfen:", Fr: "Abandonner les modifications"}
	msgDiscardConfirm = i18n.Msg{En: "Discard these changes? This cannot be undone.", Es: "¿Descartar estos cambios? No se puede deshacer.", Zh: "放弃这些更改？此操作无法撤销。", De: "Diese Änderungen verwerfen? Das kann nicht rückgängig gemacht werden.", Fr: "Abandonner ces modifications ? Cette action est irréversible."}
	msgNoChanges      = i18n.Msg{En: "No changes: the working tree is clean.", Es: "Sin cambios: el árbol de trabajo está limpio.", Zh: "没有更改：工作树是干净的。", De: "Keine Änderungen: Der Arbeitsbaum ist sauber.", Fr: "Aucun changement : l'arbre de travail est propre."}
	msgCommit         = i18n.Msg{En: "Commit", Es: "Commit", Zh: "提交", De: "Commit", Fr: "Commit"}
	msgCommitMessage  = i18n.Msg{En: "Commit message", Es: "Mensaje del commit", Zh: "提交信息", De: "Commit-Nachricht", Fr: "Message de commit"}
)

// Texts of the conflict notice of an editor. They are shown when the file changed on disk after the editor loaded it.
var (
	msgFileConflict = i18n.Msg{
		En: "The file changed on disk after the editor opened it. Nothing was saved.",
		Es: "El fichero cambió en disco después de abrir el editor. No se ha guardado nada.",
		Zh: "文件在编辑器打开后已在磁盘上被修改。尚未保存任何内容。",
		De: "Die Datei wurde auf dem Datenträger geändert, nachdem der Editor sie geöffnet hat. Es wurde nichts gespeichert.",
		Fr: "Le fichier a été modifié sur le disque après l’ouverture de l’éditeur. Rien n’a été enregistré.",
	}
	msgReloadDiscard = i18n.Msg{En: "Reload and discard", Es: "Recargar y descartar", Zh: "重新加载并放弃", De: "Neu laden und verwerfen", Fr: "Recharger et abandonner"}
	msgOverwrite     = i18n.Msg{En: "Overwrite", Es: "Sobrescribir", Zh: "覆盖", De: "Überschreiben", Fr: "Écraser"}
)
