package components

import (
	"context"
	"fmt"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The warnings of a background ingest, one message per code. The numbers and the root are filled in by knowledgeNoteText.
var (
	msgNoteIgnoredByGit       = i18n.Msg{En: "Files ignored by git are not read", Es: "Los ficheros que ignora git no se leen", Zh: "不读取 git 忽略的文件", De: "Von Git ignorierte Dateien werden nicht gelesen", Fr: "Les fichiers ignorés par git ne sont pas lus"}
	msgNoteOutsideRepo        = i18n.Msg{En: "A git repository above %[1]s is not read: only the .gitignore files inside %[1]s apply", Es: "No se lee un repositorio git por encima de %[1]s: solo aplican los .gitignore dentro de %[1]s", Zh: "不读取位于 %[1]s 之上的 git 仓库：只应用 %[1]s 内的 .gitignore 文件", De: "Ein Git-Repository oberhalb von %[1]s wird nicht gelesen: Es gelten nur die .gitignore-Dateien innerhalb von %[1]s", Fr: "Un dépôt git au-dessus de %[1]s n'est pas lu : seuls les .gitignore dans %[1]s s'appliquent"}
	msgNoteProtectedLeft      = i18n.Msg{En: "%d protected files left out", Es: "%d ficheros protegidos omitidos", Zh: "已省略 %d 个受保护的文件", De: "%d geschützte Dateien ausgelassen", Fr: "%d fichiers protégés omis"}
	msgNoteBinaryLeft         = i18n.Msg{En: "%d binary or non-UTF-8 files left out", Es: "%d ficheros binarios o no UTF-8 omitidos", Zh: "已省略 %d 个二进制或非 UTF-8 文件", De: "%d Binär- oder Nicht-UTF-8-Dateien ausgelassen", Fr: "%d fichiers binaires ou non UTF-8 omis"}
	msgNoteLargeLeft          = i18n.Msg{En: "%d files over %d KiB left out", Es: "%d ficheros de más de %d KiB omitidos", Zh: "已省略 %d 个超过 %d KiB 的文件", De: "%d Dateien über %d KiB ausgelassen", Fr: "%d fichiers de plus de %d Kio omis"}
	msgNoteEmptyLeft          = i18n.Msg{En: "%d empty files left out", Es: "%d ficheros vacíos omitidos", Zh: "已省略 %d 个空文件", De: "%d leere Dateien ausgelassen", Fr: "%d fichiers vides omis"}
	msgNoteMissingLeft        = i18n.Msg{En: "%d tracked files missing from the folder left out", Es: "%d ficheros versionados que faltan en la carpeta omitidos", Zh: "已省略 %d 个文件夹中缺失的受版本控制文件", De: "%d versionierte Dateien fehlen im Ordner und wurden ausgelassen", Fr: "%d fichiers suivis absents du dossier omis"}
	msgNoteOtherLeft          = i18n.Msg{En: "%d links and special files left out", Es: "%d enlaces y ficheros especiales omitidos", Zh: "已省略 %d 个链接和特殊文件", De: "%d Links und Sonderdateien ausgelassen", Fr: "%d liens et fichiers spéciaux omis"}
	msgNoteRefusedLeft        = i18n.Msg{En: "%d files the guard refused left out", Es: "%d ficheros rechazados por las reglas de acceso, omitidos", Zh: "已省略 %d 个被访问规则拒绝的文件", De: "%d von den Zugriffsregeln abgelehnte Dateien ausgelassen", Fr: "%d fichiers refusés par les règles d'accès omis"}
	msgNoteUnreadableLeft     = i18n.Msg{En: "%d files that could not be read left out", Es: "%d ficheros que no se pudieron leer omitidos", Zh: "已省略 %d 个无法读取的文件", De: "%d nicht lesbare Dateien ausgelassen", Fr: "%d fichiers illisibles omis"}
	msgNoteUnreadableDirsLeft = i18n.Msg{En: "%d folders that could not be read left out", Es: "%d carpetas que no se pudieron leer omitidas", Zh: "已省略 %d 个无法读取的文件夹", De: "%d nicht lesbare Ordner ausgelassen", Fr: "%d dossiers illisibles omis"}
	msgNoteFilesLimit         = i18n.Msg{En: "only the first %d files were read", Es: "solo se leyeron los primeros %d ficheros", Zh: "只读取了前 %d 个文件", De: "nur die ersten %d Dateien wurden gelesen", Fr: "seuls les %d premiers fichiers ont été lus"}
	msgNoteBytesLimit         = i18n.Msg{En: "the folder was cut at %d MiB of text", Es: "la carpeta se cortó en %d MiB de texto", Zh: "文件夹在 %d MiB 文本处被截断", De: "der Ordner wurde bei %d MiB Text abgeschnitten", Fr: "le dossier a été coupé à %d Mio de texte"}
	msgNoteEntriesLimit       = i18n.Msg{En: "the walk stopped after %d entries", Es: "el recorrido se detuvo tras %d entradas", Zh: "遍历在 %d 个条目后停止", De: "die Durchsuchung endete nach %d Einträgen", Fr: "le parcours s'est arrêté après %d entrées"}
	msgNoteFileCut            = i18n.Msg{En: "the file was cut: only the first %d KiB were read", Es: "el fichero se cortó: solo se leyeron los primeros %d KiB", Zh: "文件已截断：只读取了前 %d KiB", De: "die Datei wurde gekürzt: nur die ersten %d KiB wurden gelesen", Fr: "le fichier a été coupé : seuls les %d premiers Kio ont été lus"}
	msgNoteTextCut            = i18n.Msg{En: "the text was cut to its first %d characters", Es: "el texto se cortó a sus primeros %d caracteres", Zh: "文本已截断为前 %d 个字符", De: "der Text wurde auf die ersten %d Zeichen gekürzt", Fr: "le texte a été coupé à ses %d premiers caractères"}
	msgNoteFilesCut           = i18n.Msg{En: "%d files cut to their first %d characters", Es: "%d ficheros cortados a sus primeros %d caracteres", Zh: "%d 个文件已截断为前 %d 个字符", De: "%d Dateien auf die ersten %d Zeichen gekürzt", Fr: "%d fichiers coupés à leurs %d premiers caractères"}
	msgNoteEmbeddingsKept     = i18n.Msg{En: "the chunks are kept without embeddings: search uses only words", Es: "los fragmentos se guardan sin embeddings: la búsqueda será solo por palabras", Zh: "片段未生成向量保存：搜索只按词匹配", De: "die Abschnitte werden ohne Embeddings gespeichert: die Suche nutzt nur Wörter", Fr: "les fragments sont conservés sans embeddings : la recherche n'utilise que les mots"}

	// The names of the roots a note names, in the sentence of the outside-repository warning.
	msgRootBot       = i18n.Msg{En: "the bot's directory", Es: "«directorio del bot»", Zh: "机器人目录", De: "dem Bot-Verzeichnis", Fr: "«répertoire du bot»"}
	msgRootWorkspace = i18n.Msg{En: "the workspace", Es: "«workspace»", Zh: "工作区", De: "dem Workspace", Fr: "«workspace»"}
)

// The reasons an ingest failed, one message per code.
var (
	msgFailUnreadable = i18n.Msg{En: "the source could not be read", Es: "no se pudo leer la fuente", Zh: "无法读取该来源", De: "Die Quelle konnte nicht gelesen werden", Fr: "la source n'a pas pu être lue"}
	msgFailRefused    = i18n.Msg{En: "the path is outside the bot's directory and its workspaces", Es: "la ruta está fuera del directorio del bot y de sus workspaces", Zh: "路径位于机器人目录及其工作区之外", De: "Der Pfad liegt außerhalb des Bot-Verzeichnisses und seiner Workspaces", Fr: "le chemin est hors du répertoire du bot et de ses workspaces"}
	msgFailProtected  = i18n.Msg{En: "a protected file is never ingested", Es: "es un fichero protegido y nunca se ingiere", Zh: "受保护的文件从不导入", De: "Eine geschützte Datei wird nie aufgenommen", Fr: "un fichier protégé n'est jamais ingéré"}
	msgFailNotText    = i18n.Msg{En: "it is binary or not UTF-8 text", Es: "es binario o no es texto UTF-8", Zh: "它是二进制文件或不是 UTF-8 文本", De: "Es ist binär oder kein UTF-8-Text", Fr: "il est binaire ou n'est pas du texte UTF-8"}
	msgFailNotSource  = i18n.Msg{En: "it is neither a file nor a folder", Es: "no es un fichero ni una carpeta", Zh: "它既不是文件也不是文件夹", De: "Es ist weder eine Datei noch ein Ordner", Fr: "ce n'est ni un fichier ni un dossier"}
	msgFailEmpty      = i18n.Msg{En: "there is no content to keep", Es: "no hay contenido que guardar", Zh: "没有可保存的内容", De: "Es gibt keinen Inhalt zum Speichern", Fr: "il n'y a aucun contenu à conserver"}
	msgFailLimit      = i18n.Msg{En: "the bot has the maximum of sources: remove one before adding another", Es: "el bot ya tiene el máximo de fuentes: quita una antes de añadir otra", Zh: "机器人已达到来源数量上限：请先移除一个再添加", De: "Der Bot hat die maximale Anzahl an Quellen: Entferne eine, bevor du eine weitere hinzufügst", Fr: "le bot a atteint le maximum de sources : retirez-en une avant d'en ajouter une autre"}
	msgFailStopped    = i18n.Msg{En: "the ingest stopped unexpectedly", Es: "la ingesta se detuvo de forma inesperada", Zh: "导入意外停止", De: "Die Aufnahme wurde unerwartet beendet", Fr: "l'ingestion s'est arrêtée de façon inattendue"}
	msgFailOther      = i18n.Msg{En: "the source could not be added", Es: "no se pudo añadir la fuente", Zh: "无法添加该来源", De: "Die Quelle konnte nicht hinzugefügt werden", Fr: "la source n'a pas pu être ajoutée"}
)

// knowledgeNoteText is one warning of an ingest in the language of the request. A code the card does not know is shown as the code.
func knowledgeNoteText(ctx context.Context, note state.KnowledgeNote) string {
	switch note.Code {
	case state.NoteIgnoredByGit:
		return msgNoteIgnoredByGit.T(ctx)
	case state.NoteOutsideRepo:
		return fmt.Sprintf(msgNoteOutsideRepo.T(ctx), knowledgeRootText(ctx, note.Root))
	case state.NoteProtectedLeft:
		return fmt.Sprintf(msgNoteProtectedLeft.T(ctx), note.Count)
	case state.NoteBinaryLeft:
		return fmt.Sprintf(msgNoteBinaryLeft.T(ctx), note.Count)
	case state.NoteLargeLeft:
		return fmt.Sprintf(msgNoteLargeLeft.T(ctx), note.Count, note.Limit)
	case state.NoteEmptyLeft:
		return fmt.Sprintf(msgNoteEmptyLeft.T(ctx), note.Count)
	case state.NoteMissingLeft:
		return fmt.Sprintf(msgNoteMissingLeft.T(ctx), note.Count)
	case state.NoteOtherLeft:
		return fmt.Sprintf(msgNoteOtherLeft.T(ctx), note.Count)
	case state.NoteRefusedLeft:
		return fmt.Sprintf(msgNoteRefusedLeft.T(ctx), note.Count)
	case state.NoteUnreadableLeft:
		return fmt.Sprintf(msgNoteUnreadableLeft.T(ctx), note.Count)
	case state.NoteUnreadableDirsLeft:
		return fmt.Sprintf(msgNoteUnreadableDirsLeft.T(ctx), note.Count)
	case state.NoteFilesLimit:
		return fmt.Sprintf(msgNoteFilesLimit.T(ctx), note.Limit)
	case state.NoteBytesLimit:
		return fmt.Sprintf(msgNoteBytesLimit.T(ctx), note.Limit)
	case state.NoteEntriesLimit:
		return fmt.Sprintf(msgNoteEntriesLimit.T(ctx), note.Limit)
	case state.NoteFileCut:
		return fmt.Sprintf(msgNoteFileCut.T(ctx), note.Limit)
	case state.NoteTextCut:
		return fmt.Sprintf(msgNoteTextCut.T(ctx), note.Limit)
	case state.NoteFilesCut:
		return fmt.Sprintf(msgNoteFilesCut.T(ctx), note.Count, note.Limit)
	case state.NoteEmbeddingsKept:
		return msgNoteEmbeddingsKept.T(ctx)
	}
	return string(note.Code)
}

// knowledgeRootText names a root of a note in the language of the request.
func knowledgeRootText(ctx context.Context, root string) string {
	if root == state.RootBot {
		return msgRootBot.T(ctx)
	}
	return msgRootWorkspace.T(ctx)
}

// knowledgeFailureText is why an ingest failed, in the language of the request. A code the card does not know is shown as the code.
func knowledgeFailureText(ctx context.Context, failure state.KnowledgeFailure) string {
	switch failure {
	case state.FailureUnreadable:
		return msgFailUnreadable.T(ctx)
	case state.FailureRefused:
		return msgFailRefused.T(ctx)
	case state.FailureProtected:
		return msgFailProtected.T(ctx)
	case state.FailureNotText:
		return msgFailNotText.T(ctx)
	case state.FailureNotSource:
		return msgFailNotSource.T(ctx)
	case state.FailureEmpty:
		return msgFailEmpty.T(ctx)
	case state.FailureLimit:
		return msgFailLimit.T(ctx)
	case state.FailureStopped:
		return msgFailStopped.T(ctx)
	case state.FailureOther:
		return msgFailOther.T(ctx)
	}
	return string(failure)
}
