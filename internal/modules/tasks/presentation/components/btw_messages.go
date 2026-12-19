package components

import "iworkflow/internal/core/i18n"

// Texts of the btw thread and of the btw mode of the composer.
var (
	msgBtwBadge          = i18n.Msg{En: "btw · not saved", Es: "btw · no se guarda", Zh: "btw · 不保存", De: "btw · wird nicht gespeichert", Fr: "btw · non enregistré"}
	msgBtwCount          = i18n.Msg{En: "{n} messages · discarded when you leave", Es: "{n} mensajes · se descarta al salir", Zh: "{n} 条消息 · 离开时丢弃", De: "{n} Nachrichten · wird beim Verlassen verworfen", Fr: "{n} messages · supprimés à la sortie"}
	msgBtwFork           = i18n.Msg{En: "btw · forked at {time}", Es: "btw · bifurcado a las {time}", Zh: "btw · {time} 分叉", De: "btw · abgezweigt um {time}", Fr: "btw · bifurqué à {time}"}
	msgBtwDiscard        = i18n.Msg{En: "Discard the btw thread", Es: "Descartar el hilo btw", Zh: "丢弃 btw 线程", De: "btw-Verlauf verwerfen", Fr: "Abandonner le fil btw"}
	msgBtwReadOnly       = i18n.Msg{En: "Read-only", Es: "Solo lectura", Zh: "只读", De: "Nur lesen", Fr: "Lecture seule"}
	msgBtwTokens         = i18n.Msg{En: "Read-only · {tokens} tokens apart", Es: "Solo lectura · {tokens} tokens aparte", Zh: "只读 · 另计 {tokens} tokens", De: "Nur lesen · {tokens} Tokens separat", Fr: "Lecture seule · {tokens} tokens à part"}
	msgBtwCopy           = i18n.Msg{En: "Copy", Es: "Copiar", Zh: "复制", De: "Kopieren", Fr: "Copier"}
	msgBtwSend           = i18n.Msg{En: "Send to agent…", Es: "Enviar al agente…", Zh: "发送给智能体…", De: "An Agent senden…", Fr: "Envoyer à l’agent…"}
	msgBtwFailed         = i18n.Msg{En: "The answer failed.", Es: "No se pudo responder.", Zh: "回答失败。", De: "Die Antwort ist fehlgeschlagen.", Fr: "La réponse a échoué."}
	msgBtwModeLabel      = i18n.Msg{En: "btw mode", Es: "Modo btw", Zh: "btw 模式", De: "btw-Modus", Fr: "Mode btw"}
	msgBtwModeNotice     = i18n.Msg{En: "Read-only. The agent won’t see these messages.", Es: "Solo lectura. El agente no verá estos mensajes.", Zh: "只读。智能体看不到这些消息。", De: "Nur lesen. Der Agent sieht diese Nachrichten nicht.", Fr: "Lecture seule. L’agent ne verra pas ces messages."}
	msgBtwExit           = i18n.Msg{En: "Exit", Es: "Salir", Zh: "退出", De: "Beenden", Fr: "Quitter"}
	msgBtwAskPlaceholder = i18n.Msg{En: "Ask something about this context…", Es: "Pregunta algo sobre este contexto…", Zh: "询问关于此上下文的问题…", De: "Frag etwas zu diesem Kontext…", Fr: "Pose une question sur ce contexte…"}
	msgBtwAsk            = i18n.Msg{En: "Ask", Es: "Preguntar", Zh: "提问", De: "Fragen", Fr: "Demander"}
	msgBtwInputLabel     = i18n.Msg{En: "btw question", Es: "Pregunta btw", Zh: "btw 问题", De: "btw-Frage", Fr: "Question btw"}
	msgBtwEnter          = i18n.Msg{En: "Enter btw mode", Es: "Entrar en modo btw", Zh: "进入 btw 模式", De: "btw-Modus starten", Fr: "Passer en mode btw"}
)
