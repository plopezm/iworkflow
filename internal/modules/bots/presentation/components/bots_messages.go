package components

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// The bot, memory and skill screens are written in English and Spanish. The other languages repeat the English text, as
// the providers screen does, so the gap is visible instead of blank.

var (
	msgTabBots              = i18n.Msg{En: "Bots", Es: "Bots", Zh: "Bots", De: "Bots", Fr: "Bots"}
	msgBotsIntro            = i18n.Msg{En: "Each bot has its own memory and skills and works only inside its assigned directory. It answers with the model of its chat provider.", Es: "Cada bot tiene su propia memoria y sus skills, y solo trabaja dentro de su directorio asignado. Responde con el modelo de su proveedor de chat.", Zh: "Each bot has its own memory and skills and works only inside its assigned directory. It answers with the model of its chat provider.", De: "Each bot has its own memory and skills and works only inside its assigned directory. It answers with the model of its chat provider.", Fr: "Each bot has its own memory and skills and works only inside its assigned directory. It answers with the model of its chat provider."}
	msgNewBot               = i18n.Msg{En: "New bot", Es: "Nuevo bot", Zh: "New bot", De: "New bot", Fr: "New bot"}
	msgNoBots               = i18n.Msg{En: "No bots yet", Es: "Aún no hay bots", Zh: "No bots yet", De: "No bots yet", Fr: "No bots yet"}
	msgNoBotsHint           = bilingual("Create a bot and give it a working directory.", "Crea un bot y asígnale un directorio de trabajo.")
	msgNoBotsNeedsProvider  = bilingual("You need a chat provider first.", "Antes necesitas un proveedor de chat.")
	msgConfigureProviders   = bilingual("Configure providers", "Configurar proveedores")
	msgBotConfigure         = bilingual("Configure", "Configurar")
	msgBotNotFound          = i18n.Msg{En: "This bot does not exist.", Es: "Este bot no existe.", Zh: "This bot does not exist.", De: "This bot does not exist.", Fr: "This bot does not exist."}
	msgBackToBots           = i18n.Msg{En: "Back to bots", Es: "Volver a los bots", Zh: "Back to bots", De: "Back to bots", Fr: "Back to bots"}
	msgNewBotTitle          = i18n.Msg{En: "New bot", Es: "Nuevo bot", Zh: "New bot", De: "New bot", Fr: "New bot"}
	msgEditBotTitle         = i18n.Msg{En: "Edit bot", Es: "Editar bot", Zh: "Edit bot", De: "Edit bot", Fr: "Edit bot"}
	msgConfirmDeleteBot     = i18n.Msg{En: "Delete this bot? Its memory and skills are deleted too.", Es: "¿Eliminar este bot? Su memoria y sus skills también se eliminan.", Zh: "Delete this bot? Its memory and skills are deleted too.", De: "Delete this bot? Its memory and skills are deleted too.", Fr: "Delete this bot? Its memory and skills are deleted too."}
	msgBotCreated           = i18n.Msg{En: "Bot created.", Es: "Bot creado.", Zh: "Bot created.", De: "Bot created.", Fr: "Bot created."}
	msgBotSaved             = i18n.Msg{En: "Bot saved.", Es: "Bot guardado.", Zh: "Bot saved.", De: "Bot saved.", Fr: "Bot saved."}
	msgBotDeleted           = i18n.Msg{En: "Bot deleted.", Es: "Bot eliminado.", Zh: "Bot deleted.", De: "Bot deleted.", Fr: "Bot deleted."}
	msgBotName              = i18n.Msg{En: "Name", Es: "Nombre", Zh: "Name", De: "Name", Fr: "Name"}
	msgBotPrompt            = i18n.Msg{En: "System prompt", Es: "Prompt de sistema", Zh: "System prompt", De: "System prompt", Fr: "System prompt"}
	msgBotNoPrompt          = i18n.Msg{En: "No system prompt.", Es: "Sin prompt de sistema.", Zh: "No system prompt.", De: "No system prompt.", Fr: "No system prompt."}
	msgBotChatProvider      = i18n.Msg{En: "Chat provider", Es: "Proveedor de chat", Zh: "Chat provider", De: "Chat provider", Fr: "Chat provider"}
	msgBotChatModel         = i18n.Msg{En: "Chat model", Es: "Modelo de chat", Zh: "Chat model", De: "Chat model", Fr: "Chat model"}
	msgBotEffort            = i18n.Msg{En: "Effort", Es: "Esfuerzo", Zh: "Effort", De: "Effort", Fr: "Effort"}
	msgEffortDefault        = i18n.Msg{En: "Provider default", Es: "Por defecto del proveedor", Zh: "Provider default", De: "Provider default", Fr: "Provider default"}
	msgEffortLow            = i18n.Msg{En: "Low", Es: "Bajo", Zh: "Low", De: "Low", Fr: "Low"}
	msgEffortMedium         = i18n.Msg{En: "Medium", Es: "Medio", Zh: "Medium", De: "Medium", Fr: "Medium"}
	msgEffortHigh           = i18n.Msg{En: "High", Es: "Alto", Zh: "High", De: "High", Fr: "High"}
	msgBotEmbeddingProvider = i18n.Msg{En: "Embeddings provider", Es: "Proveedor de embeddings", Zh: "Embeddings provider", De: "Embeddings provider", Fr: "Embeddings provider"}
	msgBotEmbeddingModel    = i18n.Msg{En: "Embeddings model", Es: "Modelo de embeddings", Zh: "Embeddings model", De: "Embeddings model", Fr: "Embeddings model"}
	msgNoEmbeddings         = i18n.Msg{En: "None (keywords only)", Es: "Ninguno (solo palabras)", Zh: "无（仅关键词）", De: "Keine (nur Stichwörter)", Fr: "Aucun (mots-clés seuls)"}
	msgChooseProviderFirst  = i18n.Msg{En: "Choose a provider first", Es: "Elige primero un proveedor", Zh: "Choose a provider first", De: "Choose a provider first", Fr: "Choose a provider first"}
	msgChooseModel          = i18n.Msg{En: "Choose a model", Es: "Elige un modelo", Zh: "Choose a model", De: "Choose a model", Fr: "Choose a model"}
	msgModelsLoading        = i18n.Msg{En: "Loading models…", Es: "Cargando modelos…", Zh: "Loading models…", De: "Loading models…", Fr: "Loading models…"}
	msgModelsFailed         = i18n.Msg{En: "The models could not be listed", Es: "No se pudieron listar los modelos", Zh: "The models could not be listed", De: "The models could not be listed", Fr: "The models could not be listed"}
	msgModelNotListed       = i18n.Msg{En: "(not listed by the provider)", Es: "(no listado por el proveedor)", Zh: "(not listed by the provider)", De: "(not listed by the provider)", Fr: "(not listed by the provider)"}
	msgNoModelsListed       = i18n.Msg{En: "The provider lists no models.", Es: "El proveedor no lista modelos.", Zh: "The provider lists no models.", De: "The provider lists no models.", Fr: "The provider lists no models."}
	msgRetryModels          = i18n.Msg{En: "Retry", Es: "Reintentar", Zh: "重试", De: "Erneut versuchen", Fr: "Réessayer"}
	msgChooseProvider       = i18n.Msg{En: "Choose a provider", Es: "Elige un proveedor", Zh: "Choose a provider", De: "Choose a provider", Fr: "Choose a provider"}
	msgBotWorkdir           = i18n.Msg{En: "Assigned directory", Es: "Directorio asignado", Zh: "Assigned directory", De: "Assigned directory", Fr: "Assigned directory"}
	msgBotWorkdirHint       = i18n.Msg{En: "An absolute path. The bot does not leave it without your permission.", Es: "Una ruta absoluta. El bot no sale de ella sin tu permiso.", Zh: "An absolute path. The bot does not leave it without your permission.", De: "An absolute path. The bot does not leave it without your permission.", Fr: "An absolute path. The bot does not leave it without your permission."}
	msgBotWorkdirChoose     = i18n.Msg{En: "Choose…", Es: "Elegir…", Zh: "选择…", De: "Auswählen…", Fr: "Choisir…"}
	msgBotToolsets          = i18n.Msg{En: "Toolsets", Es: "Toolsets", Zh: "Toolsets", De: "Toolsets", Fr: "Toolsets"}
	msgBotStatus            = i18n.Msg{En: "Status", Es: "Estado", Zh: "Status", De: "Status", Fr: "Status"}
	msgStatusActive         = i18n.Msg{En: "Active", Es: "Activo", Zh: "Active", De: "Active", Fr: "Active"}
	msgStatusPaused         = i18n.Msg{En: "Paused", Es: "Pausado", Zh: "Paused", De: "Paused", Fr: "Paused"}
	msgNoToolsets           = i18n.Msg{En: "No toolsets enabled.", Es: "Ningún toolset activo.", Zh: "No toolsets enabled.", De: "No toolsets enabled.", Fr: "No toolsets enabled."}
	msgToolsetMemory        = i18n.Msg{En: "Memory: save and edit its own memories", Es: "Memoria: guardar y editar sus recuerdos", Zh: "Memory: save and edit its own memories", De: "Memory: save and edit its own memories", Fr: "Memory: save and edit its own memories"}
	msgToolsetSessionSearch = i18n.Msg{En: "Past conversations", Es: "Conversaciones pasadas", Zh: "Past conversations", De: "Past conversations", Fr: "Past conversations"}
	msgToolsetSkillManage   = i18n.Msg{En: "Skill editing (its own skills)", Es: "Editar skills (las suyas)", Zh: "Skill editing (its own skills)", De: "Skill editing (its own skills)", Fr: "Skill editing (its own skills)"}
	msgToolsetCronJobs      = i18n.Msg{En: "Schedules", Es: "Programaciones", Zh: "Schedules", De: "Schedules", Fr: "Schedules"}
	msgToolsetNotify        = i18n.Msg{En: "Notifications in the app", Es: "Notificaciones en la app", Zh: "Notifications in the app", De: "Notifications in the app", Fr: "Notifications in the app"}
	msgToolsetHTTP          = i18n.Msg{En: "HTTP requests", Es: "Peticiones HTTP", Zh: "HTTP requests", De: "HTTP requests", Fr: "HTTP requests"}
	msgToolsetSkills        = i18n.Msg{En: "Markdown skills (read)", Es: "Skills markdown (leer)", Zh: "Markdown skills (read)", De: "Markdown skills (read)", Fr: "Markdown skills (read)"}
	msgToolsetSkillScripts  = i18n.Msg{En: "Script skills (run)", Es: "Skills de script (ejecutar)", Zh: "Script skills (run)", De: "Script skills (run)", Fr: "Script skills (run)"}
	msgToolsetFS            = i18n.Msg{En: "Files: read, write and edit in its directory", Es: "Ficheros: leer, escribir y editar en su directorio", Zh: "Files: read, write and edit in its directory", De: "Files: read, write and edit in its directory", Fr: "Files: read, write and edit in its directory"}
	msgToolsetBash          = i18n.Msg{En: "Shell (bash) in its directory", Es: "Shell (bash) en su directorio", Zh: "Shell (bash) in its directory", De: "Shell (bash) in its directory", Fr: "Shell (bash) in its directory"}
	msgToolsetWeb           = i18n.Msg{En: "Internet: search and fetch", Es: "Internet: buscar y leer", Zh: "Internet: search and fetch", De: "Internet: search and fetch", Fr: "Internet: search and fetch"}
	msgToolsetIntegrations  = i18n.Msg{En: "Integrations: read, and write after your approval", Es: "Integraciones: leer, y escribir tras tu aprobación", Zh: "Integrations: read, and write after your approval", De: "Integrations: read, and write after your approval", Fr: "Integrations: read, and write after your approval"}
	msgToolsetWorkspaces    = i18n.Msg{En: "Workspaces: list, and register a folder after your approval", Es: "Workspaces: listar, y registrar una carpeta tras tu aprobación", Zh: "Workspaces: list, and register a folder after your approval", De: "Workspaces: list, and register a folder after your approval", Fr: "Workspaces: list, and register a folder after your approval"}
	msgToolsetTasks         = i18n.Msg{En: "Tasks: list and read, and create or start after your approval", Es: "Tareas: listar y leer, y crear o iniciar tras tu aprobación", Zh: "Tasks: list and read, and create or start after your approval", De: "Tasks: list and read, and create or start after your approval", Fr: "Tasks: list and read, and create or start after your approval"}
	msgToolsetKnowledge     = i18n.Msg{En: "Knowledge: add text and web pages as sources, list and remove them", Es: "Conocimiento: añadir textos y páginas web como fuentes, listarlas y eliminarlas", Zh: "Knowledge: add text and web pages as sources, list and remove them", De: "Knowledge: add text and web pages as sources, list and remove them", Fr: "Knowledge: add text and web pages as sources, list and remove them"}

	// The workspaces section of the editor: the registered workspaces the bot may see, read-only or writable.
	msgBotWorkspaces       = i18n.Msg{En: "Workspaces it can see", Es: "Espacios de trabajo que puede ver", Zh: "可见的工作区", De: "Workspaces, die er sieht", Fr: "Espaces de travail visibles"}
	msgBotWorkspacesHint   = i18n.Msg{En: "Read-only by default. Tick write to let the bot change files there. A workspace that is the bot's directory or lies inside it has full access, files and shell, whatever its mode. Any other one is reached only by the file tools (read, write, edit), at its real path; sandboxed shell commands never do; without an OS sandbox, a shell command you approve is not confined and can reach them. It applies to chats and scheduled runs.", Es: "Solo lectura por defecto. Marca escribir para que el bot pueda cambiar ficheros ahí. Un espacio que es el directorio del bot o está dentro de él tiene acceso completo, ficheros y shell, sea cual sea su modo. Los demás solo los alcanzan las herramientas de fichero (leer, escribir, editar), por su ruta real; los comandos de shell con sandbox nunca; sin sandbox del sistema, un comando de shell que apruebes no está confinado y puede llegar a ellos. Aplica a chats y ejecuciones programadas.", Zh: "默认只读。勾选“写入”后，机器人可以修改那里的文件。与机器人目录相同或位于其中的工作区拥有完全访问权限（文件和 shell），与其模式无关。其他工作区只有文件工具（读取、写入、编辑）能按真实路径访问；沙箱中的 shell 命令从不能访问。没有操作系统沙箱时，你批准的 shell 命令不受限制，可以访问它们。适用于聊天和定时运行。", De: "Standardmäßig nur lesend. Mit „schreiben“ darf der Bot dort Dateien ändern. Ein Workspace, der das Verzeichnis des Bots ist oder darin liegt, hat vollen Zugriff, Dateien und Shell, unabhängig von seinem Modus. Alle anderen erreichen nur die Dateiwerkzeuge (lesen, schreiben, bearbeiten) unter ihrem echten Pfad. Shell-Befehle in der Sandbox erreichen sie nie; ohne Betriebssystem-Sandbox ist ein von dir genehmigter Shell-Befehl nicht eingeschränkt und kann sie erreichen. Gilt für Chats und geplante Läufe.", Fr: "Lecture seule par défaut. Cochez écrire pour que le bot puisse modifier les fichiers. Un espace de travail qui est le dossier du bot ou s'y trouve a un accès complet, fichiers et shell, quel que soit son mode. Les autres ne sont accessibles que par les outils de fichiers (lire, écrire, éditer), à leur chemin réel. Les commandes shell en bac à sable ne les atteignent jamais ; sans bac à sable du système, une commande shell que vous approuvez n'est pas confinée et peut les atteindre. S'applique aux discussions et aux exécutions planifiées."}
	msgNoWorkspaces        = i18n.Msg{En: "No workspaces registered.", Es: "No hay espacios de trabajo registrados.", Zh: "没有已注册的工作区。", De: "Keine Workspaces registriert.", Fr: "Aucun espace de travail enregistré."}
	msgWorkspaceSee        = i18n.Msg{En: "See", Es: "Ver", Zh: "可见", De: "Sehen", Fr: "Voir"}
	msgWorkspaceWrite      = i18n.Msg{En: "Write (read and write)", Es: "Escribir (leer y escribir)", Zh: "写入（读写）", De: "Schreiben (lesen und schreiben)", Fr: "Écrire (lire et écrire)"}
	msgWorkspaceRefused    = i18n.Msg{En: "Cannot be given to a bot: it is or contains the app data folder or your home folder, or lies inside the app data folder.", Es: "No se puede dar a un bot: es o contiene la carpeta de datos de la app o tu carpeta personal, o está dentro de la carpeta de datos.", Zh: "无法提供给机器人：它是应用数据文件夹或你的主目录，包含它们，或位于应用数据文件夹内。", De: "Kann keinem Bot gegeben werden: Er ist der App-Datenordner oder dein Home-Ordner, enthält sie oder liegt im App-Datenordner.", Fr: "Impossible à donner à un bot : il est ou contient le dossier de données de l'app ou votre dossier personnel, ou se trouve dans le dossier de données."}
	msgMemoryTitle         = i18n.Msg{En: "Memory", Es: "Memoria", Zh: "Memory", De: "Memory", Fr: "Memory"}
	msgMemoryIntro         = i18n.Msg{En: "What the bot remembers. When it answers, it recalls the memories closest to the question.", Es: "Lo que recuerda el bot. Al responder, recupera los recuerdos más parecidos a la pregunta.", Zh: "What the bot remembers. When it answers, it recalls the memories closest to the question.", De: "What the bot remembers. When it answers, it recalls the memories closest to the question.", Fr: "What the bot remembers. When it answers, it recalls the memories closest to the question."}
	msgNewMemory           = i18n.Msg{En: "New memory", Es: "Nuevo recuerdo", Zh: "New memory", De: "New memory", Fr: "New memory"}
	msgEditMemory          = i18n.Msg{En: "Edit memory", Es: "Editar recuerdo", Zh: "Edit memory", De: "Edit memory", Fr: "Edit memory"}
	msgNoMemories          = i18n.Msg{En: "No memories yet.", Es: "Aún no hay recuerdos.", Zh: "No memories yet.", De: "No memories yet.", Fr: "No memories yet."}
	msgMemoryContent       = i18n.Msg{En: "Content", Es: "Contenido", Zh: "Content", De: "Content", Fr: "Content"}
	msgMemoryUpdated       = i18n.Msg{En: "Updated", Es: "Actualizado", Zh: "Updated", De: "Updated", Fr: "Updated"}
	msgMemorySaved         = i18n.Msg{En: "Memory saved.", Es: "Recuerdo guardado.", Zh: "Memory saved.", De: "Memory saved.", Fr: "Memory saved."}
	msgMemorySavedLexical  = i18n.Msg{En: "Memory saved without a vector: the embeddings failed, so it is found by keywords only.", Es: "Recuerdo guardado sin vector: los embeddings fallaron, así que solo se encuentra por palabras clave.", Zh: "Memory saved without a vector: the embeddings failed, so it is found by keywords only.", De: "Memory saved without a vector: the embeddings failed, so it is found by keywords only.", Fr: "Memory saved without a vector: the embeddings failed, so it is found by keywords only."}
	msgMemoryDeleted       = i18n.Msg{En: "Memory deleted.", Es: "Recuerdo eliminado.", Zh: "Memory deleted.", De: "Memory deleted.", Fr: "Memory deleted."}
	msgConfirmDeleteMemory = i18n.Msg{En: "Delete this memory?", Es: "¿Eliminar este recuerdo?", Zh: "Delete this memory?", De: "Delete this memory?", Fr: "Delete this memory?"}
	msgSkillsTitle         = i18n.Msg{En: "Skills", Es: "Skills", Zh: "Skills", De: "Skills", Fr: "Skills"}
	msgSkillsIntro         = i18n.Msg{En: "Markdown skills the bot loads when it needs them. Script skills run commands: you create them outside this screen, and here you can only delete them.", Es: "Skills markdown que el bot carga cuando las necesita. Las skills de script ejecutan comandos: se crean fuera de esta pantalla y aquí solo se pueden eliminar.", Zh: "Markdown skills the bot loads when it needs them. Script skills run commands: you create them outside this screen, and here you can only delete them.", De: "Markdown skills the bot loads when it needs them. Script skills run commands: you create them outside this screen, and here you can only delete them.", Fr: "Markdown skills the bot loads when it needs them. Script skills run commands: you create them outside this screen, and here you can only delete them."}
	msgNewSkill            = i18n.Msg{En: "New skill", Es: "Nueva skill", Zh: "New skill", De: "New skill", Fr: "New skill"}
	msgEditSkill           = i18n.Msg{En: "Edit skill", Es: "Editar skill", Zh: "Edit skill", De: "Edit skill", Fr: "Edit skill"}
	msgNoSkills            = i18n.Msg{En: "No skills yet.", Es: "Aún no hay skills.", Zh: "No skills yet.", De: "No skills yet.", Fr: "No skills yet."}
	msgSkillName           = i18n.Msg{En: "Name", Es: "Nombre", Zh: "Name", De: "Name", Fr: "Name"}
	msgSkillNameHint       = i18n.Msg{En: "The name cannot change. To rename a skill, delete it and create another.", Es: "El nombre no cambia. Para renombrar una skill, elimínala y crea otra.", Zh: "The name cannot change. To rename a skill, delete it and create another.", De: "The name cannot change. To rename a skill, delete it and create another.", Fr: "The name cannot change. To rename a skill, delete it and create another."}
	msgSkillDescription    = i18n.Msg{En: "Description", Es: "Descripción", Zh: "Description", De: "Description", Fr: "Description"}
	msgSkillInstructions   = i18n.Msg{En: "Instructions", Es: "Instrucciones", Zh: "Instructions", De: "Instructions", Fr: "Instructions"}
	msgSkillKindMarkdown   = i18n.Msg{En: "Markdown", Es: "Markdown", Zh: "Markdown", De: "Markdown", Fr: "Markdown"}
	msgSkillKindScript     = i18n.Msg{En: "Script", Es: "Script", Zh: "Script", De: "Script", Fr: "Script"}
	msgSkillCommand        = i18n.Msg{En: "Command", Es: "Comando", Zh: "Command", De: "Command", Fr: "Command"}
	msgSkillScriptNoEdit   = i18n.Msg{En: "Script skills cannot be edited here.", Es: "Las skills de script no se editan desde aquí.", Zh: "Script skills cannot be edited here.", De: "Script skills cannot be edited here.", Fr: "Script skills cannot be edited here."}
	msgSkillSaved          = i18n.Msg{En: "Skill saved.", Es: "Skill guardada.", Zh: "Skill saved.", De: "Skill saved.", Fr: "Skill saved."}
	msgSkillDeleted        = i18n.Msg{En: "Skill deleted.", Es: "Skill eliminada.", Zh: "Skill deleted.", De: "Skill deleted.", Fr: "Skill deleted."}
	msgSkillsUnavailable   = i18n.Msg{En: "Stored but unreadable, so not shown:", Es: "Guardadas pero ilegibles, no se muestran:", Zh: "Stored but unreadable, so not shown:", De: "Stored but unreadable, so not shown:", Fr: "Stored but unreadable, so not shown:"}
	msgConfirmDeleteSkill  = i18n.Msg{En: "Delete this skill?", Es: "¿Eliminar esta skill?", Zh: "Delete this skill?", De: "Delete this skill?", Fr: "Delete this skill?"}
)

// toolsetText is the label of a toolset in the editor and the detail.
func toolsetText(ctx context.Context, value string) string {
	switch value {
	case "memory":
		return msgToolsetMemory.T(ctx)
	case "session_search":
		return msgToolsetSessionSearch.T(ctx)
	case "skill_manage":
		return msgToolsetSkillManage.T(ctx)
	case "cronjob_manage":
		return msgToolsetCronJobs.T(ctx)
	case "notify":
		return msgToolsetNotify.T(ctx)
	case "http_request":
		return msgToolsetHTTP.T(ctx)
	case "skills":
		return msgToolsetSkills.T(ctx)
	case "skill_scripts":
		return msgToolsetSkillScripts.T(ctx)
	case "fs":
		return msgToolsetFS.T(ctx)
	case "bash":
		return msgToolsetBash.T(ctx)
	case "web":
		return msgToolsetWeb.T(ctx)
	case "integrations":
		return msgToolsetIntegrations.T(ctx)
	case "workspaces":
		return msgToolsetWorkspaces.T(ctx)
	case "tasks":
		return msgToolsetTasks.T(ctx)
	case "knowledge":
		return msgToolsetKnowledge.T(ctx)
	default:
		return value
	}
}

// effortText is the label of a reasoning effort.
func effortText(ctx context.Context, effort string) string {
	switch effort {
	case "low":
		return msgEffortLow.T(ctx)
	case "medium":
		return msgEffortMedium.T(ctx)
	case "high":
		return msgEffortHigh.T(ctx)
	default:
		return msgEffortDefault.T(ctx)
	}
}

// BotsTabTitle is the title of the bots tab.
func BotsTabTitle(ctx context.Context) string { return msgTabBots.T(ctx) }

// BotMemoryTabTitle is the title of the memory tab of one bot.
func BotMemoryTabTitle(ctx context.Context, botName string) string {
	return msgMemoryTitle.T(ctx) + " · " + botName
}

// BotSkillsTabTitle is the title of the skills tab of one bot.
func BotSkillsTabTitle(ctx context.Context, botName string) string {
	return msgSkillsTitle.T(ctx) + " · " + botName
}
