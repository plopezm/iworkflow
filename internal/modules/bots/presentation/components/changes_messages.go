package components

import (
	"context"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The change history is written in English and Spanish, like the schedules screen (see bilingual).
var (
	msgLinkChanges           = bilingual("Change history", "Historial de cambios")
	msgChangesTitle          = bilingual("Change history", "Historial de cambios")
	msgChangesIntro          = bilingual("What the bot changed in its memory and its skills, newest first. You can undo any change; the undo is recorded too.", "Lo que el bot cambió en su memoria y en sus skills, de más reciente a más antigua. Puedes deshacer cualquier cambio; el deshacer también queda registrado.")
	msgChangesLimited        = bilingual("Only the 50 most recent changes are listed.", "Solo se muestran los 50 cambios más recientes.")
	msgNoChanges             = bilingual("No changes yet. When the bot saves something in its memory or creates a skill, it shows up here.", "Aún no hay cambios. Cuando el bot guarde algo en su memoria o cree una skill, aparecerá aquí.")
	msgChangesUnreadable     = bilingual("The history could not be read:", "No se pudo leer el historial:")
	msgEntityMemory          = bilingual("Memory", "Memoria")
	msgEntitySkill           = bilingual("Skill", "Skill")
	msgActionCreate          = bilingual("Created", "Creada")
	msgActionUpdate          = bilingual("Edited", "Editada")
	msgActionDelete          = bilingual("Deleted", "Borrada")
	msgActorBot              = bilingual("The bot", "El bot")
	msgActorUser             = bilingual("You", "Tú")
	msgUndone                = bilingual("Undone", "Deshecho")
	msgUndoesEarlier         = bilingual("Undoes an earlier change", "Deshace un cambio anterior")
	msgChangeUnreadable      = bilingual("This change cannot be read.", "Este cambio no se puede leer.")
	msgSeeBeforeAfter        = bilingual("See before and after", "Ver antes y después")
	msgBefore                = bilingual("Before", "Antes")
	msgAfter                 = bilingual("After", "Después")
	msgNothingBefore         = bilingual("Nothing: it did not exist yet.", "Nada: todavía no existía.")
	msgNothingAfter          = bilingual("Nothing: it no longer exists.", "Nada: ya no existe.")
	msgUndoAction            = bilingual("Undo…", "Deshacer…")
	msgConfirmQuestion       = bilingual("Undo this change?", "¿Deshacer este cambio?")
	msgEffectCreate          = bilingual("What this change created is removed.", "Se quita lo que creó este cambio.")
	msgEffectUpdate          = bilingual("The previous text comes back.", "Vuelve el texto anterior.")
	msgEffectDelete          = bilingual("What this change deleted comes back as it was.", "Vuelve lo que borró este cambio, tal como estaba.")
	msgEffectNote            = bilingual("The undo is recorded as a new change, so you can undo it too. Nothing else is touched.", "El deshacer queda registrado como un cambio nuevo, que también puedes deshacer. No se toca nada más.")
	msgConfirmUndo           = bilingual("Undo this change", "Deshacer este cambio")
	msgNoticeChangeReverted  = bilingual("Change undone. It is recorded as a new change.", "Cambio deshecho. Queda registrado como un cambio nuevo.")
	msgProblemChangeNotFound = bilingual("This change is no longer in the history.", "Este cambio ya no está en el historial.")
	msgProblemChangeReverted = bilingual("This change was already undone.", "Este cambio ya se deshizo.")
	msgProblemBotNotFound    = bilingual("This bot no longer exists.", "Este bot ya no existe.")
	msgProblemRevertConflict = bilingual("This item changed after this change. Undo the most recent change on it first.", "Este elemento cambió después de este cambio. Deshaz primero el cambio más reciente sobre él.")
	msgFieldText             = bilingual("Text", "Texto")
	msgFieldName             = bilingual("Name", "Nombre")
	msgFieldDescription      = bilingual("Description", "Descripción")
	msgFieldKind             = bilingual("Type", "Tipo")
	msgFieldInstructions     = bilingual("Instructions", "Instrucciones")
	msgFieldCommand          = bilingual("Command", "Comando")
	msgFieldInputSchema      = bilingual("Input schema", "Esquema de entrada")
	msgFieldTimeout          = bilingual("Time limit (seconds)", "Tiempo máximo (segundos)")
	msgKindMarkdown          = bilingual("Markdown instructions", "Instrucciones en markdown")
	msgKindScript            = bilingual("Script", "Script")
)

// BotChangesTabTitle is the title of the change history tab of one bot.
func BotChangesTabTitle(ctx context.Context, botName string) string {
	return msgChangesTitle.T(ctx) + " · " + botName
}

// changeNoticeText is the confirmation of an action the history made.
func changeNoticeText(ctx context.Context, notice state.Notice) string {
	if notice == state.NoticeChangeReverted {
		return msgNoticeChangeReverted.T(ctx)
	}
	return ""
}

// changeProblemText explains a refusal of the history in the language of the page.
func changeProblemText(ctx context.Context, problem state.Problem) string {
	switch problem {
	case state.ProblemChangeNotFound:
		return msgProblemChangeNotFound.T(ctx)
	case state.ProblemChangeReverted:
		return msgProblemChangeReverted.T(ctx)
	case state.ProblemRevertConflict:
		return msgProblemRevertConflict.T(ctx)
	case state.ProblemBotNotFound:
		return msgProblemBotNotFound.T(ctx)
	}
	return ""
}

// entityText is the kind of thing a change touched.
func entityText(ctx context.Context, entity string) string {
	if entity == "skill" {
		return msgEntitySkill.T(ctx)
	}
	return msgEntityMemory.T(ctx)
}

// actionText is what a change did to its entity.
func actionText(ctx context.Context, action string) string {
	switch action {
	case "create":
		return msgActionCreate.T(ctx)
	case "delete":
		return msgActionDelete.T(ctx)
	}
	return msgActionUpdate.T(ctx)
}

// actorText says who made a change.
func actorText(ctx context.Context, actor string) string {
	if actor == "bot" {
		return msgActorBot.T(ctx)
	}
	return msgActorUser.T(ctx)
}

// effectText says what undoing a change does to the entity, so the confirmation can say it before the user agrees.
func effectText(ctx context.Context, action string) string {
	switch action {
	case "create":
		return msgEffectCreate.T(ctx)
	case "delete":
		return msgEffectDelete.T(ctx)
	}
	return msgEffectUpdate.T(ctx)
}

// fieldLabelText names one part of a stored state.
func fieldLabelText(ctx context.Context, key string) string {
	switch key {
	case "content":
		return msgFieldText.T(ctx)
	case "name":
		return msgFieldName.T(ctx)
	case "description":
		return msgFieldDescription.T(ctx)
	case "kind":
		return msgFieldKind.T(ctx)
	case "instructions":
		return msgFieldInstructions.T(ctx)
	case "command":
		return msgFieldCommand.T(ctx)
	case "input_schema":
		return msgFieldInputSchema.T(ctx)
	case "timeout":
		return msgFieldTimeout.T(ctx)
	}
	return key
}

// fieldValueText is the value of a part of a stored state. A skill kind is named in words; anything else is the text as stored.
func fieldValueText(ctx context.Context, field state.ChangeField) string {
	switch {
	case field.Key == "kind" && field.Value == "markdown":
		return msgKindMarkdown.T(ctx)
	case field.Key == "kind" && field.Value == "script":
		return msgKindScript.T(ctx)
	}
	return field.Value
}
