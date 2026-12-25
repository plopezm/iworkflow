package components

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// Messages of the MCP servers screen, in the five languages of the app.
var (
	msgLinkMCP            = i18n.Msg{En: "MCP servers", Es: "Servidores MCP", Zh: "MCP 服务器", De: "MCP-Server", Fr: "Serveurs MCP"}
	msgMCPTitle           = i18n.Msg{En: "MCP servers", Es: "Servidores MCP", Zh: "MCP 服务器", De: "MCP-Server", Fr: "Serveurs MCP"}
	msgMCPIntro           = i18n.Msg{En: "External tools this bot can use: a remote server over HTTP, or a local command that runs on this machine. Their tools ask for approval unless you mark them as read.", Es: "Herramientas externas que el bot puede usar: un servidor remoto por HTTP o un comando local que se ejecuta en esta máquina. Sus herramientas piden aprobación salvo que las marques como lectura.", Zh: "此机器人可以使用的外部工具：通过 HTTP 访问的远程服务器，或在本机运行的本地命令。除非标记为读取，否则其工具需要批准。", De: "Externe Werkzeuge, die dieser Bot nutzen kann: ein Remote-Server über HTTP oder ein lokaler Befehl auf diesem Rechner. Ihre Werkzeuge fragen nach Freigabe, außer Sie markieren sie als Lesen.", Fr: "Outils externes que ce bot peut utiliser : un serveur distant en HTTP ou une commande locale exécutée sur cette machine. Leurs outils demandent une approbation, sauf si vous les marquez comme lecture."}
	msgMCPIntegrationsOff = i18n.Msg{En: "The Integrations toolset is off for this bot, so none of these servers is offered to it. Turn it on in the bot's toolsets.", Es: "El toolset Integraciones está desactivado en este bot, así que no se le ofrece ninguno de estos servidores. Actívalo en sus toolsets.", Zh: "此机器人已关闭“集成”工具集，因此不会向它提供这些服务器。请在其工具集中启用它。", De: "Das Toolset Integrationen ist für diesen Bot deaktiviert, daher wird ihm keiner dieser Server angeboten. Aktivieren Sie es bei den Toolsets des Bots.", Fr: "Le toolset Intégrations est désactivé pour ce bot, donc aucun de ces serveurs ne lui est proposé. Activez-le dans les toolsets du bot."}
	msgMCPNone            = i18n.Msg{En: "No MCP servers yet.", Es: "Aún no hay servidores MCP.", Zh: "尚无 MCP 服务器。", De: "Noch keine MCP-Server.", Fr: "Aucun serveur MCP pour l'instant."}
	msgMCPNew             = i18n.Msg{En: "New server", Es: "Nuevo servidor", Zh: "新建服务器", De: "Neuer Server", Fr: "Nouveau serveur"}
	msgMCPNewTitle        = i18n.Msg{En: "New MCP server", Es: "Nuevo servidor MCP", Zh: "新建 MCP 服务器", De: "Neuer MCP-Server", Fr: "Nouveau serveur MCP"}
	msgMCPEditTitle       = i18n.Msg{En: "Edit MCP server", Es: "Editar servidor MCP", Zh: "编辑 MCP 服务器", De: "MCP-Server bearbeiten", Fr: "Modifier le serveur MCP"}
	msgMCPTest            = i18n.Msg{En: "Test connection", Es: "Probar conexión", Zh: "测试连接", De: "Verbindung testen", Fr: "Tester la connexion"}
	msgMCPName            = i18n.Msg{En: "Name", Es: "Nombre", Zh: "名称", De: "Name", Fr: "Nom"}
	msgMCPKind            = i18n.Msg{En: "Type", Es: "Tipo", Zh: "类型", De: "Typ", Fr: "Type"}
	msgMCPKindRemote      = i18n.Msg{En: "Remote (HTTP URL)", Es: "Remoto (URL HTTP)", Zh: "远程（HTTP 地址）", De: "Remote (HTTP-URL)", Fr: "Distant (URL HTTP)"}
	msgMCPKindLocal       = i18n.Msg{En: "Local command", Es: "Comando local", Zh: "本地命令", De: "Lokaler Befehl", Fr: "Commande locale"}
	msgMCPEnabled         = i18n.Msg{En: "Enabled", Es: "Activado", Zh: "启用", De: "Aktiviert", Fr: "Activé"}
	msgMCPDisabled        = i18n.Msg{En: "Disabled", Es: "Desactivado", Zh: "已停用", De: "Deaktiviert", Fr: "Désactivé"}
	msgMCPURL             = i18n.Msg{En: "URL", Es: "URL", Zh: "URL", De: "URL", Fr: "URL"}
	msgMCPURLHint         = i18n.Msg{En: "https, or http for localhost only. A query value is never shown: keep the shown URL to keep the stored one.", Es: "https, o http solo para localhost. Un valor de consulta nunca se muestra: deja la URL mostrada para conservar la guardada.", Zh: "https，或仅限 localhost 的 http。查询参数的值从不显示：保留显示的 URL 即可保留已保存的 URL。", De: "https, oder http nur für localhost. Ein Abfragewert wird nie angezeigt: Lassen Sie die angezeigte URL unverändert, bleibt die gespeicherte erhalten.", Fr: "https, ou http uniquement pour localhost. Une valeur de requête n'est jamais affichée : garder l'URL affichée conserve celle enregistrée."}
	msgMCPAuthHeader      = i18n.Msg{En: "Token header", Es: "Cabecera del token", Zh: "令牌请求头", De: "Token-Header", Fr: "En-tête du jeton"}
	msgMCPAuthHeaderHint  = i18n.Msg{En: "Authorization when empty.", Es: "Authorization si está vacío.", Zh: "留空则为 Authorization。", De: "Leer: Authorization.", Fr: "Vide : Authorization."}
	msgMCPToken           = i18n.Msg{En: "Token", Es: "Token", Zh: "令牌", De: "Token", Fr: "Jeton"}
	msgMCPTokenStored     = i18n.Msg{En: "A token is stored. Leave the field empty to keep it.", Es: "Hay un token guardado. Deja el campo vacío para conservarlo.", Zh: "已保存令牌。留空则保留。", De: "Ein Token ist gespeichert. Leer lassen, um es zu behalten.", Fr: "Un jeton est enregistré. Laissez le champ vide pour le garder."}
	msgMCPTokenSet        = i18n.Msg{En: "Token stored", Es: "Token guardado", Zh: "已保存令牌", De: "Token gespeichert", Fr: "Jeton enregistré"}
	msgMCPNoToken         = i18n.Msg{En: "No token stored.", Es: "No hay token guardado.", Zh: "未保存令牌。", De: "Kein Token gespeichert.", Fr: "Aucun jeton enregistré."}
	msgMCPClearToken      = i18n.Msg{En: "Remove the stored token", Es: "Quitar el token guardado", Zh: "移除已保存的令牌", De: "Gespeichertes Token entfernen", Fr: "Supprimer le jeton enregistré"}
	msgMCPCommand         = i18n.Msg{En: "Command", Es: "Comando", Zh: "命令", De: "Befehl", Fr: "Commande"}
	msgMCPCommandHint     = i18n.Msg{En: "A program name from the PATH, or an absolute path. It runs without a shell, in the server's own folder under the app data folder, never in the bot's directory: a relative path in the arguments resolves there. A command inside the bot's directory or a writable workspace is refused.", Es: "Un nombre de programa del PATH o una ruta absoluta. Se ejecuta sin shell, en la carpeta propia del servidor dentro de los datos de la app, nunca en el directorio del bot: una ruta relativa en los argumentos se resuelve ahí. Un comando dentro del directorio del bot o de un espacio de trabajo con escritura se rechaza.", Zh: "PATH 中的程序名或绝对路径。不经过 shell 运行，在应用数据目录下该服务器自己的文件夹中运行，绝不在机器人的目录中：参数中的相对路径在那里解析。位于机器人目录或可写工作区中的命令会被拒绝。", De: "Ein Programmname aus dem PATH oder ein absoluter Pfad. Er läuft ohne Shell im eigenen Ordner des Servers im Datenordner der App, nie im Verzeichnis des Bots: ein relativer Pfad in den Argumenten wird dort aufgelöst. Ein Befehl im Verzeichnis des Bots oder in einem beschreibbaren Arbeitsbereich wird abgelehnt.", Fr: "Un nom de programme du PATH ou un chemin absolu. Il s'exécute sans shell dans le dossier propre du serveur, sous le dossier de données de l'application, jamais dans le dossier du bot : un chemin relatif dans les arguments y est résolu. Une commande située dans le dossier du bot ou dans un espace de travail accessible en écriture est refusée."}
	msgMCPArgs            = i18n.Msg{En: "Arguments (one per line)", Es: "Argumentos (uno por línea)", Zh: "参数（每行一个）", De: "Argumente (eine Zeile pro Argument)", Fr: "Arguments (un par ligne)"}
	msgMCPEnv             = i18n.Msg{En: "Environment (NAME=VALUE, one per line)", Es: "Entorno (NOMBRE=VALOR, uno por línea)", Zh: "环境变量（NAME=VALUE，每行一个）", De: "Umgebung (NAME=WERT, eine Zeile pro Eintrag)", Fr: "Environnement (NOM=VALEUR, un par ligne)"}
	msgMCPEnvHint         = i18n.Msg{En: "Values are write-only and never shown. A name without a new value keeps the stored value.", Es: "Los valores solo se escriben y nunca se muestran. Un nombre sin valor nuevo conserva el valor guardado.", Zh: "值只写不显示。没有新值的名称将保留已保存的值。", De: "Werte sind nur schreibbar und werden nie angezeigt. Ein Name ohne neuen Wert behält den gespeicherten Wert.", Fr: "Les valeurs sont en écriture seule et jamais affichées. Un nom sans nouvelle valeur garde la valeur enregistrée."}
	msgMCPConfirmLocal    = i18n.Msg{En: "I confirm this command runs on this machine with exactly these arguments and environment names.", Es: "Confirmo que este comando se ejecuta en esta máquina con exactamente estos argumentos y nombres de entorno.", Zh: "我确认此命令将在本机以这些参数和环境变量名运行。", De: "Ich bestätige, dass dieser Befehl auf diesem Rechner genau mit diesen Argumenten und Umgebungsnamen läuft.", Fr: "Je confirme que cette commande s'exécute sur cette machine avec exactement ces arguments et ces noms d'environnement."}
	msgMCPLocalWarning    = i18n.Msg{En: "A local command runs on this machine with your user's rights. Read it in full before you confirm.", Es: "Un comando local se ejecuta en esta máquina con los permisos de tu usuario. Léelo completo antes de confirmar.", Zh: "本地命令会以你的用户权限在本机运行。确认前请完整阅读。", De: "Ein lokaler Befehl läuft auf diesem Rechner mit Ihren Benutzerrechten. Lesen Sie ihn vollständig, bevor Sie bestätigen.", Fr: "Une commande locale s'exécute sur cette machine avec les droits de votre utilisateur. Lisez-la en entier avant de confirmer."}
	msgMCPStoredCommand   = i18n.Msg{En: "Stored command:", Es: "Comando guardado:", Zh: "已保存的命令：", De: "Gespeicherter Befehl:", Fr: "Commande enregistrée :"}
	msgMCPReadTools       = i18n.Msg{En: "Read tools (run without asking):", Es: "Herramientas de lectura (se ejecutan sin preguntar):", Zh: "读取工具（无需询问即可运行）：", De: "Lese-Werkzeuge (laufen ohne Nachfrage):", Fr: "Outils de lecture (exécutés sans demander) :"}
	msgMCPNoReadTools     = i18n.Msg{En: "No tool is marked as read: each one asks for approval.", Es: "Ninguna herramienta está marcada como lectura: cada una pide aprobación.", Zh: "没有标记为读取的工具：每个都需要批准。", De: "Kein Werkzeug ist als Lesen markiert: jedes fragt nach Freigabe.", Fr: "Aucun outil n'est marqué comme lecture : chacun demande une approbation."}
	msgMCPEnvNames        = i18n.Msg{En: "Environment names:", Es: "Nombres de entorno:", Zh: "环境变量名：", De: "Umgebungsnamen:", Fr: "Noms d'environnement :"}
	msgMCPHeader          = i18n.Msg{En: "Token header:", Es: "Cabecera del token:", Zh: "令牌请求头：", De: "Token-Header:", Fr: "En-tête du jeton :"}
	msgMCPTools           = i18n.Msg{En: "Tools", Es: "Herramientas", Zh: "工具", De: "Werkzeuge", Fr: "Outils"}
	msgMCPNoTools         = i18n.Msg{En: "The server offers no tools.", Es: "El servidor no ofrece herramientas.", Zh: "该服务器未提供工具。", De: "Der Server bietet keine Werkzeuge an.", Fr: "Le serveur ne propose aucun outil."}
	msgMCPRead            = i18n.Msg{En: "read", Es: "lectura", Zh: "读取", De: "lesen", Fr: "lecture"}
	msgMCPWrite           = i18n.Msg{En: "write", Es: "escritura", Zh: "写入", De: "schreiben", Fr: "écriture"}
	msgMCPMarkRead        = i18n.Msg{En: "Read", Es: "Lectura", Zh: "读取", De: "Lesen", Fr: "Lecture"}
	msgMCPSaveMarks       = i18n.Msg{En: "Save read marks", Es: "Guardar marcas de lectura", Zh: "保存读取标记", De: "Lese-Markierungen speichern", Fr: "Enregistrer les marques de lecture"}
	msgMCPUnreachable     = i18n.Msg{En: "The server could not be reached:", Es: "No se pudo conectar con el servidor:", Zh: "无法连接到服务器：", De: "Der Server ist nicht erreichbar:", Fr: "Le serveur est injoignable :"}
	msgMCPConfirmDelete   = i18n.Msg{En: "Remove this MCP server? Its read marks go with it.", Es: "¿Quitar este servidor MCP? Sus marcas de lectura se quitan con él.", Zh: "移除此 MCP 服务器？其读取标记将一并移除。", De: "Diesen MCP-Server entfernen? Seine Lese-Markierungen werden mit entfernt.", Fr: "Supprimer ce serveur MCP ? Ses marques de lecture sont supprimées avec lui."}
	msgMCPSaved           = i18n.Msg{En: "MCP server saved.", Es: "Servidor MCP guardado.", Zh: "MCP 服务器已保存。", De: "MCP-Server gespeichert.", Fr: "Serveur MCP enregistré."}
	msgMCPRemoved         = i18n.Msg{En: "MCP server removed.", Es: "Servidor MCP eliminado.", Zh: "MCP 服务器已移除。", De: "MCP-Server entfernt.", Fr: "Serveur MCP supprimé."}
	msgMCPMarksSaved      = i18n.Msg{En: "Read marks saved.", Es: "Marcas de lectura guardadas.", Zh: "读取标记已保存。", De: "Lese-Markierungen gespeichert.", Fr: "Marques de lecture enregistrées."}
)

// mcpKindText is the label of a server kind.
func mcpKindText(ctx context.Context, kind string) string {
	if kind == "local" {
		return msgMCPKindLocal.T(ctx)
	}
	return msgMCPKindRemote.T(ctx)
}

// mcpAccessText is the label of a tool's access.
func mcpAccessText(ctx context.Context, access string) string {
	if access == "read" {
		return msgMCPRead.T(ctx)
	}
	return msgMCPWrite.T(ctx)
}
