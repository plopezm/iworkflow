package components

import (
	"context"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The schedules screen is written in English and Spanish, like the other bots screens. The other languages repeat the
// English text, so the gap is visible instead of blank.
func bilingual(en string, es string) i18n.Msg {
	return i18n.Msg{En: en, Es: es, Zh: en, De: en, Fr: en}
}

var (
	msgLinkSchedules           = bilingual("Schedules", "Programaciones")
	msgSchedulesTitle          = bilingual("Schedules", "Programaciones")
	msgSchedulesIntro          = bilingual("Instructions the bot runs on its own, once or on a timetable. Every run is kept in the history below.", "Instrucciones que el bot ejecuta por su cuenta, una vez o según un horario. Cada ejecución queda en el historial de abajo.")
	msgBotPausedNotice         = bilingual("This bot is paused, so its schedules do not fire. Resume the bot to run them.", "Este bot está pausado, así que sus programaciones no se disparan. Reanúdalo para que se ejecuten.")
	msgScheduleListTitle       = bilingual("Scheduled", "Programadas")
	msgNewSchedule             = bilingual("New schedule", "Nueva programación")
	msgEditSchedule            = bilingual("Edit schedule", "Editar programación")
	msgNoSchedules             = bilingual("No schedules yet. Create one to have the bot work at a set time, even when you are away.", "Aún no hay programaciones. Crea una para que el bot trabaje a una hora fija, aunque no estés.")
	msgNoSchedulesHint         = bilingual("Each schedule has an instruction, a time and optional skills.", "Cada programación tiene una instrucción, un momento y skills opcionales.")
	msgSchedulesUnreadable     = bilingual("The schedules could not be read:", "No se pudieron leer las programaciones:")
	msgRunningNow              = bilingual("Running", "En curso")
	msgRunningHint             = bilingual("A run of this schedule is already in progress.", "Ya hay una ejecución de esta programación en curso.")
	msgRunNow                  = bilingual("Run now", "Ejecutar ya")
	msgPause                   = bilingual("Pause", "Pausar")
	msgResume                  = bilingual("Resume", "Reanudar")
	msgConfirmDeleteSchedule   = bilingual("Delete this schedule? Its run history is deleted too.", "¿Eliminar esta programación? Su historial de ejecuciones también se elimina.")
	msgNextRun                 = bilingual("Next run", "Próxima ejecución")
	msgPausedNoNextRun         = bilingual("Paused. It runs again once you resume it.", "Pausada. Volverá a ejecutarse al reanudarla.")
	msgCompletedHint           = bilingual("This one-off already ran. Run it now, or create another.", "Esta tarea única ya se ejecutó. Ejecútala ya o crea otra.")
	msgNoSkillsAttached        = bilingual("No skills attached.", "Sin skills adjuntas.")
	msgSkillsAttached          = bilingual("Skills", "Skills")
	msgShowInstruction         = bilingual("Show instruction", "Ver instrucción")
	msgKindOnce                = bilingual("Once", "Una vez")
	msgKindRecurring           = bilingual("Recurring", "Recurrente")
	msgStatusCompleted         = bilingual("Completed", "Completada")
	msgScheduleName            = bilingual("Name", "Nombre")
	msgSchedulePrompt          = bilingual("Instruction", "Instrucción")
	msgSchedulePromptHint      = bilingual("What the bot does each time it runs.", "Lo que hace el bot cada vez que se ejecuta.")
	msgScheduleWhen            = bilingual("When", "Cuándo")
	msgScheduleWhenHint        = bilingual("Examples: «every day at 9:00», «every 2 hours», «tomorrow at 8:30», «2026-12-25 10:00», or a five-field cron expression such as «0 9 * * 1-5».", "Ejemplos: «cada día a las 9:00», «cada 2 horas», «mañana a las 8:30», «2026-12-25 10:00», o una expresión cron de cinco campos, como «0 9 * * 1-5».")
	msgScheduleWhenPlaceholder = bilingual("every day at 9:00", "cada día a las 9:00")
	msgScheduleSkills          = bilingual("Skills", "Skills")
	msgScheduleSkillsHint      = bilingual("Optional, up to ten. The run loads the ones you check.", "Opcional, hasta diez. La ejecución carga las que marques.")
	msgScheduleNoSkills        = bilingual("This bot has no skills yet. Add one in its skills tab to attach it here.", "Este bot aún no tiene skills. Añade una en su pestaña de skills para adjuntarla aquí.")
	msgSkillMissing            = bilingual("(no longer exists)", "(ya no existe)")
	msgExecutionsTitle         = bilingual("Runs", "Ejecuciones")
	msgExecutionsIntro         = bilingual("What each run did, newest first. This list updates by itself.", "Qué hizo cada ejecución, de la más reciente a la más antigua. Esta lista se actualiza sola.")
	msgNoExecutions            = bilingual("No runs yet. They appear here when a schedule fires or when you run one now.", "Aún no hay ejecuciones. Aparecen aquí cuando una programación se dispara o cuando la ejecutas ya.")
	msgExecutionsUnreadable    = bilingual("The runs could not be read:", "No se pudo leer el historial:")
	msgOriginScheduled         = bilingual("Scheduled", "Programada")
	msgOriginManual            = bilingual("Run now", "Ejecutada ya")
	msgExecRunning             = bilingual("Running", "En curso")
	msgExecSucceeded           = bilingual("Succeeded", "Correcta")
	msgExecFailed              = bilingual("Failed", "Fallida")
	msgExecStopped             = bilingual("Stopped", "Parada")
	msgExecSkipped             = bilingual("Skipped", "Omitida")
	msgStartedAt               = bilingual("Started", "Inicio")
	msgEndedAt                 = bilingual("Ended", "Fin")
	msgStillRunning            = bilingual("still running", "sigue en curso")
	msgRunError                = bilingual("Error", "Error")
	msgStopRun                 = bilingual("Stop run", "Parar esta ejecución")
	msgShowOutput              = bilingual("Show output", "Ver salida")
	msgNoOutput                = bilingual("No output.", "Sin salida.")
	msgOutputTruncated         = bilingual("Only the start of the output is shown.", "Solo se muestra el inicio de la salida.")
	msgNoticeScheduleCreated   = bilingual("Schedule created.", "Programación creada.")
	msgNoticeScheduleSaved     = bilingual("Schedule saved.", "Programación guardada.")
	msgNoticeSchedulePaused    = bilingual("Schedule paused.", "Programación pausada.")
	msgNoticeScheduleResumed   = bilingual("Schedule resumed.", "Programación reanudada.")
	msgNoticeScheduleDeleted   = bilingual("Schedule deleted.", "Programación eliminada.")
	msgNoticeRunStarted        = bilingual("Run started. The result appears in the history below.", "Ejecución iniciada. El resultado aparece en el historial de abajo.")
	msgNoticeRunStopping       = bilingual("Stop requested. The run ends in a moment.", "Parada pedida. La ejecución terminará en un momento.")
	msgProblemScheduleNotFound = bilingual("This schedule does not exist.", "Esta programación no existe.")
	msgProblemScheduleRunning  = bilingual("This schedule is already running.", "Esta programación ya se está ejecutando.")
	msgProblemTooManyRuns      = bilingual("Too many runs are in progress. Try again when one ends.", "Hay demasiadas ejecuciones en curso. Inténtalo cuando termine alguna.")
	msgProblemSchedulerStopped = bilingual("The scheduler is not running, so the run cannot start.", "El planificador no está activo, así que la ejecución no puede empezar.")
	msgProblemBotPaused        = bilingual("The bot is paused. Resume it to run its schedules.", "El bot está pausado. Reanúdalo para ejecutar sus programaciones.")
	msgProblemCompleted        = bilingual("This one-off already ran, so it cannot be resumed. Run it now, or create another.", "Esta tarea única ya se ejecutó y no se puede reanudar. Ejecútala ya o crea otra.")
	msgProblemScheduleLimit    = bilingual("This bot already keeps the most schedules it can.", "Este bot ya tiene el máximo de programaciones permitidas.")
	msgProblemRunNotRunning    = bilingual("That run is no longer in progress.", "Esa ejecución ya no está en curso.")
)

// BotSchedulesTabTitle is the title of the schedules tab of one bot.
func BotSchedulesTabTitle(ctx context.Context, botName string) string {
	return msgSchedulesTitle.T(ctx) + " · " + botName
}

// scheduleNoticeText is the confirmation of an action the schedules screen made.
func scheduleNoticeText(ctx context.Context, notice state.Notice) string {
	switch notice {
	case state.NoticeScheduleCreated:
		return msgNoticeScheduleCreated.T(ctx)
	case state.NoticeScheduleSaved:
		return msgNoticeScheduleSaved.T(ctx)
	case state.NoticeSchedulePaused:
		return msgNoticeSchedulePaused.T(ctx)
	case state.NoticeScheduleResumed:
		return msgNoticeScheduleResumed.T(ctx)
	case state.NoticeScheduleDeleted:
		return msgNoticeScheduleDeleted.T(ctx)
	case state.NoticeRunStarted:
		return msgNoticeRunStarted.T(ctx)
	case state.NoticeRunStopping:
		return msgNoticeRunStopping.T(ctx)
	default:
		return ""
	}
}

// scheduleProblemText explains a refusal of the schedules screen.
func scheduleProblemText(ctx context.Context, problem state.Problem) string {
	switch problem {
	case state.ProblemScheduleNotFound:
		return msgProblemScheduleNotFound.T(ctx)
	case state.ProblemScheduleRunning:
		return msgProblemScheduleRunning.T(ctx)
	case state.ProblemTooManyRuns:
		return msgProblemTooManyRuns.T(ctx)
	case state.ProblemSchedulerStopped:
		return msgProblemSchedulerStopped.T(ctx)
	case state.ProblemBotPaused:
		return msgProblemBotPaused.T(ctx)
	case state.ProblemCompleted:
		return msgProblemCompleted.T(ctx)
	case state.ProblemScheduleLimit:
		return msgProblemScheduleLimit.T(ctx)
	case state.ProblemRunNotRunning:
		return msgProblemRunNotRunning.T(ctx)
	default:
		return ""
	}
}

// scheduleStatusText is the label of a schedule's status. The label says the state, so colour is never the only cue.
func scheduleStatusText(ctx context.Context, status state.ScheduleStatus) string {
	switch status {
	case state.SchedulePaused:
		return msgStatusPaused.T(ctx)
	case state.ScheduleCompleted:
		return msgStatusCompleted.T(ctx)
	default:
		return msgStatusActive.T(ctx)
	}
}

// scheduleStatusVariant is the badge colour of a schedule's status; the text carries the meaning.
func scheduleStatusVariant(status state.ScheduleStatus) string {
	switch status {
	case state.SchedulePaused:
		return "warn"
	case state.ScheduleCompleted:
		return "muted"
	default:
		return "ok"
	}
}

// executionStatusText is the label of a run's state.
func executionStatusText(ctx context.Context, status state.ExecutionStatus) string {
	switch status {
	case state.ExecutionRunning:
		return msgExecRunning.T(ctx)
	case state.ExecutionFailed:
		return msgExecFailed.T(ctx)
	case state.ExecutionStopped:
		return msgExecStopped.T(ctx)
	case state.ExecutionSkipped:
		return msgExecSkipped.T(ctx)
	default:
		return msgExecSucceeded.T(ctx)
	}
}

// executionStatusVariant is the badge colour of a run's state; the text carries the meaning.
func executionStatusVariant(status state.ExecutionStatus) string {
	switch status {
	case state.ExecutionRunning:
		return "info"
	case state.ExecutionFailed:
		return "error"
	case state.ExecutionSucceeded:
		return "ok"
	default:
		return "muted"
	}
}

// originText says what started a run.
func originText(ctx context.Context, origin string) string {
	if origin == "scheduled" {
		return msgOriginScheduled.T(ctx)
	}
	return msgOriginManual.T(ctx)
}

// scheduleKindText says whether a schedule fires on a timetable or once.
func scheduleKindText(ctx context.Context, recurring bool) string {
	if recurring {
		return msgKindRecurring.T(ctx)
	}
	return msgKindOnce.T(ctx)
}
