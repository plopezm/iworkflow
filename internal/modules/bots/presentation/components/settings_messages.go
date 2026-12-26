package components

import "iworkflow/internal/core/i18n"

// The settings of a bot have the deletion card's title and what it removes. The other languages repeat the English text.
var (
	msgDeleteBotTitle = i18n.Msg{En: "Delete bot", Es: "Eliminar bot", Zh: "Delete bot", De: "Delete bot", Fr: "Delete bot"}
	msgDeleteBotHint  = i18n.Msg{En: "Deletes the bot with its memory, skills and schedules.", Es: "Borra el bot con su memoria, sus skills y sus programaciones.", Zh: "Deletes the bot with its memory, skills and schedules.", De: "Deletes the bot with its memory, skills and schedules.", Fr: "Deletes the bot with its memory, skills and schedules."}
)
