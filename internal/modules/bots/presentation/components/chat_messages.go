package components

import (
	"context"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The chat screen is written in English and Spanish, like the other bots screens.
var (
	msgChatTitle              = bilingual("Chat", "Chat")
	msgLinkChat               = bilingual("Chat", "Chat")
	msgChatSessionsTitle      = bilingual("Conversations", "Conversaciones")
	msgChatNewConversation    = bilingual("New conversation", "Nueva conversación")
	msgChatNoConversations    = bilingual("No conversations yet.", "Aún no hay conversaciones.")
	msgChatUntitled           = bilingual("New conversation", "Conversación nueva")
	msgChatStarted            = bilingual("Started", "Empezó")
	msgChatEmptyTitle         = bilingual("Nothing said yet", "Todavía no hay mensajes")
	msgChatEmpty              = bilingual("Start a conversation with this bot. Every message stays in the bot's file, next to its memory.", "Escribe al bot para empezar una conversación. Cada mensaje queda en el fichero del bot, junto a su memoria.")
	msgChatYou                = bilingual("You", "Tú")
	msgChatThinking           = bilingual("Thinking…", "Pensando…")
	msgChatStop               = bilingual("Stop", "Detener")
	msgChatStopping           = bilingual("Stopping the answer…", "Parando la respuesta…")
	msgChatSend               = bilingual("Send", "Enviar")
	msgChatNewShort           = bilingual("New", "Nueva")
	msgChatInputLabel         = bilingual("Message to the bot", "Mensaje para el bot")
	msgChatInputPlaceholder   = bilingual("Ask something, or tell the bot what to do.", "Pregunta algo o dile al bot qué hacer.")
	msgChatInputHint          = bilingual("Enter sends. Shift+Enter starts a new line.", "Enter envía. Mayús+Enter añade una línea.")
	msgChatNoteStopped        = bilingual("The answer was stopped.", "La respuesta se paró.")
	msgChatNoteInterrupted    = bilingual("The answer was interrupted because iworkflow stopped.", "La respuesta se interrumpió porque iworkflow se paró.")
	msgChatNoteEmpty          = bilingual("The bot answered with no text.", "El bot respondió sin texto.")
	msgChatNoteFailed         = bilingual("The answer failed:", "La respuesta falló:")
	msgChatToolUsed           = bilingual("Tool", "Herramienta")
	msgChatToolOK             = bilingual("Done", "Hecho")
	msgChatToolFailed         = bilingual("Refused or failed", "Rechazada o fallida")
	msgChatShowOutput         = bilingual("Show output", "Ver salida")
	msgChatPendingTitle       = bilingual("Permission requests waiting for you", "Permisos pendientes de tu respuesta")
	msgChatPendingHint        = bilingual("The bot cannot answer them. Review them on the permissions screen.", "El bot no puede responderlos. Revísalos en la pantalla de permisos.")
	msgChatPendingLink        = bilingual("View permissions", "Ver permisos")
	msgChatBack               = bilingual("Back to bot", "Volver al bot")
	msgChatLimited            = bilingual("Only the last 200 messages are shown.", "Solo se muestran los últimos 200 mensajes.")
	msgChatLogLabel           = bilingual("Conversation", "Conversación")
	msgChatNotFound           = bilingual("This bot was not found.", "No se encontró este bot.")
	msgChatSessionMissing     = bilingual("This conversation no longer exists.", "Esta conversación ya no existe.")
	msgChatSessionsUnreadable = bilingual("The conversations could not be read:", "No se pudieron leer las conversaciones:")
	msgChatLogUnreadable      = bilingual("The conversation could not be read:", "No se pudo leer la conversación:")
	msgChatPendingUnreadable  = bilingual("The permission requests could not be read:", "No se pudieron leer los permisos:")
	msgChatProblemTurn        = bilingual("A reply is already in progress in this conversation. Your message was kept in the box, not sent.", "Ya hay una respuesta en curso en esta conversación. Tu mensaje se quedó en el cuadro, sin enviar.")
	msgChatProblemEmpty       = bilingual("Write a message before sending it.", "Escribe un mensaje antes de enviarlo.")
	msgChatProblemNothingStop = bilingual("There is no answer to stop.", "No hay ninguna respuesta que parar.")
	msgChatProblemStopped     = bilingual("The chat is not running right now.", "El chat no está activo ahora mismo.")
	msgChatProblemPaused      = bilingual("This bot is paused. Resume it to chat with it.", "Este bot está pausado. Reanúdalo para chatear con él.")
	msgChatBotPausedNotice    = bilingual("This bot is paused: it does not answer until you resume it.", "Este bot está pausado: no responde hasta que lo reanudes.")
	msgChatDraftKept          = bilingual("Your message is still in the box below.", "Tu mensaje sigue en el cuadro de abajo.")
	msgChatStatusPlaceholder  = bilingual("Status", "Estado")
	msgChatRunningInConv      = bilingual("answering", "respondiendo")
	msgChatToolStatusUnknown  = bilingual("Unknown status", "Estado desconocido")
	msgChatPendingCountLabel  = bilingual("Pending requests", "Peticiones pendientes")
)

// BotChatTabTitle is the title of the chat tab of one bot.
func BotChatTabTitle(ctx context.Context, botName string) string {
	return msgChatTitle.T(ctx) + " · " + botName
}

// chatProblemText is the refusal the chat screen explains in the page's language.
func chatProblemText(ctx context.Context, problem state.Problem) string {
	switch problem {
	case state.ProblemBotNotFound:
		return msgChatNotFound.T(ctx)
	case state.ProblemSessionMissing:
		return msgChatSessionMissing.T(ctx)
	case state.ProblemTurnInProgress:
		return msgChatProblemTurn.T(ctx)
	case state.ProblemEmptyMessage:
		return msgChatProblemEmpty.T(ctx)
	case state.ProblemNothingToStop:
		return msgChatProblemNothingStop.T(ctx)
	case state.ProblemChatStopped:
		return msgChatProblemStopped.T(ctx)
	case state.ProblemBotPaused:
		return msgChatProblemPaused.T(ctx)
	}
	return ""
}

// chatNoteText names how a turn ended, from the note's code. A failed note keeps its detail, which the caller shows after it.
func chatNoteText(ctx context.Context, code string) string {
	switch code {
	case "stopped":
		return msgChatNoteStopped.T(ctx)
	case "interrupted":
		return msgChatNoteInterrupted.T(ctx)
	case "empty":
		return msgChatNoteEmpty.T(ctx)
	case "failed":
		return msgChatNoteFailed.T(ctx)
	}
	return msgChatStatusPlaceholder.T(ctx)
}

// toolStatusText and toolStatusVariant say whether a tool call worked. The status is the one the tool output records.
func toolStatusText(ctx context.Context, status string) string {
	switch status {
	case "ok":
		return msgChatToolOK.T(ctx)
	case "error":
		return msgChatToolFailed.T(ctx)
	}
	return msgChatToolStatusUnknown.T(ctx)
}

func toolStatusVariant(status string) string {
	switch status {
	case "ok":
		return "ok"
	case "error":
		return "error"
	}
	return "muted"
}

// runningText is the value of the log's running flag, which the page reads to decide whether to poll.
func runningText(running bool) string {
	if running {
		return "true"
	}
	return "false"
}

// conversationTitle is the title of a conversation in the list: its first message, cut to one line, or a placeholder.
func conversationTitle(ctx context.Context, title string) string {
	if title == "" {
		return msgChatUntitled.T(ctx)
	}
	return title
}
