package components

import "iworkflow/internal/core/i18n"

var (
	msgKnowledgeSourcesTitle = i18n.Msg{En: "Knowledge sources", Es: "Fuentes de conocimiento", Zh: "知识来源", De: "Wissensquellen", Fr: "Sources de connaissances"}
	msgAddFromServer         = i18n.Msg{En: "Add from the server", Es: "Añadir del servidor", Zh: "从服务器添加", De: "Vom Server hinzufügen", Fr: "Ajouter depuis le serveur"}
	msgKnowledgeSourcesHint  = i18n.Msg{En: "A file or a folder of the server, inside the bot's directory or its workspaces. It is read in the background.", Es: "Un fichero o una carpeta del servidor, dentro del directorio del bot o de sus workspaces. Se lee en segundo plano.", Zh: "服务器上的文件或文件夹，位于机器人目录或其工作区内。在后台读取。", De: "Eine Datei oder ein Ordner des Servers, innerhalb des Bot-Verzeichnisses oder seiner Workspaces. Wird im Hintergrund gelesen.", Fr: "Un fichier ou un dossier du serveur, dans le dossier du bot ou dans ses workspaces. Lu en arrière-plan."}
	msgNoKnowledgeSources    = i18n.Msg{En: "No sources yet.", Es: "Sin fuentes todavía.", Zh: "暂无来源。", De: "Noch keine Quellen.", Fr: "Aucune source pour l'instant."}
	msgKnowledgeRunning      = i18n.Msg{En: "In progress", Es: "En curso", Zh: "进行中", De: "Läuft", Fr: "En cours"}
	msgKnowledgeDone         = i18n.Msg{En: "Done", Es: "Listo", Zh: "完成", De: "Fertig", Fr: "Terminé"}
	msgKnowledgeFailed       = i18n.Msg{En: "Error", Es: "Error", Zh: "错误", De: "Fehler", Fr: "Erreur"}
)
