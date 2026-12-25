package components

import "iworkflow/internal/core/i18n"

// Texts of a btw answer and of the btw mode of the composer.
var (
	msgBtwFailed         = i18n.Msg{En: "The answer failed.", Es: "No se pudo responder.", Zh: "回答失败。", De: "Die Antwort ist fehlgeschlagen.", Fr: "La réponse a échoué."}
	msgBtwModeLabel      = i18n.Msg{En: "btw mode", Es: "Modo btw", Zh: "btw 模式", De: "btw-Modus", Fr: "Mode btw"}
	msgBtwModeNotice     = i18n.Msg{En: "Read-only. The agent won’t see these messages.", Es: "Solo lectura. El agente no verá estos mensajes.", Zh: "只读。智能体看不到这些消息。", De: "Nur lesen. Der Agent sieht diese Nachrichten nicht.", Fr: "Lecture seule. L’agent ne verra pas ces messages."}
	msgBtwExit           = i18n.Msg{En: "Exit", Es: "Salir", Zh: "退出", De: "Beenden", Fr: "Quitter"}
	msgBtwAskPlaceholder = i18n.Msg{En: "Ask something about this context…", Es: "Pregunta algo sobre este contexto…", Zh: "询问关于此上下文的问题…", De: "Frag etwas zu diesem Kontext…", Fr: "Pose une question sur ce contexte…"}
	msgBtwAsk            = i18n.Msg{En: "Ask", Es: "Preguntar", Zh: "提问", De: "Fragen", Fr: "Demander"}
	msgBtwInputLabel     = i18n.Msg{En: "btw question", Es: "Pregunta btw", Zh: "btw 问题", De: "btw-Frage", Fr: "Question btw"}
)
