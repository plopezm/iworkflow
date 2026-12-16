// Package pages holds the templ pages of the summaries module.
package pages

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// User-facing texts of the summaries screen.
var (
	msgTitle        = i18n.Msg{En: "Summaries", Es: "Resúmenes", Zh: "摘要", De: "Zusammenfassungen", Fr: "Résumés"}
	msgIntro        = i18n.Msg{En: "Pick two dates to summarize the tasks finished or in progress in that period. With the summary block switch off, only the original request of each task is used, so no AI is involved.", Es: "Elige dos fechas para resumir las tareas terminadas o a medias en ese periodo. Con el interruptor del bloque de resumen desactivado, solo se usa la petición original de cada tarea, así que no interviene ninguna IA.", Zh: "选择两个日期,汇总该期间已完成或进行中的任务。摘要开关关闭时仅使用每个任务的原始请求,不涉及任何 AI。", De: "Wähle zwei Daten, um die in diesem Zeitraum abgeschlossenen oder laufenden Aufgaben zusammenzufassen. Ist der Schalter für den Zusammenfassungsblock aus, wird nur die ursprüngliche Anfrage jeder Aufgabe verwendet, es ist keine KI beteiligt.", Fr: "Choisissez deux dates pour résumer les tâches terminées ou en cours sur cette période. Si le bloc de résumé est désactivé, seule la demande d'origine de chaque tâche est utilisée, sans IA."}
	msgFrom         = i18n.Msg{En: "From", Es: "Desde", Zh: "从", De: "Von", Fr: "Du"}
	msgTo           = i18n.Msg{En: "To", Es: "Hasta", Zh: "到", De: "Bis", Fr: "Au"}
	msgGenerate     = i18n.Msg{En: "Generate summary", Es: "Generar resumen", Zh: "生成摘要", De: "Zusammenfassung erstellen", Fr: "Générer le résumé"}
	msgDone         = i18n.Msg{En: "Finished tasks", Es: "Tareas hechas", Zh: "已完成任务", De: "Abgeschlossene Aufgaben", Fr: "Tâches terminées"}
	msgInProgress   = i18n.Msg{En: "Tasks in progress", Es: "Tareas a medias", Zh: "进行中的任务", De: "Laufende Aufgaben", Fr: "Tâches en cours"}
	msgNoTasks      = i18n.Msg{En: "No tasks in this period.", Es: "No hay tareas en este periodo.", Zh: "此期间没有任务。", De: "Keine Aufgaben in diesem Zeitraum.", Fr: "Aucune tâche sur cette période."}
	msgGenerating   = i18n.Msg{En: "Generating summary…", Es: "Generando resumen…", Zh: "正在生成摘要…", De: "Zusammenfassung wird erstellt…", Fr: "Génération du résumé…"}
	msgGenerated    = i18n.Msg{En: "Summary generated", Es: "Resumen generado", Zh: "摘要已生成", De: "Zusammenfassung erstellt", Fr: "Résumé généré"}
	msgFailed       = i18n.Msg{En: "The summary could not be generated", Es: "No se pudo generar el resumen", Zh: "无法生成摘要", De: "Die Zusammenfassung konnte nicht erstellt werden", Fr: "Impossible de générer le résumé"}
	msgSaved        = i18n.Msg{En: "Generated summaries", Es: "Resúmenes generados", Zh: "已生成的摘要", De: "Erstellte Zusammenfassungen", Fr: "Résumés générés"}
	msgNoFiles      = i18n.Msg{En: "No summaries generated yet.", Es: "Aún no hay resúmenes generados.", Zh: "尚未生成摘要。", De: "Noch keine Zusammenfassungen erstellt.", Fr: "Aucun résumé généré pour l'instant."}
	msgViewPDF      = i18n.Msg{En: "View PDF", Es: "Ver PDF", Zh: "查看 PDF", De: "PDF ansehen", Fr: "Voir le PDF"}
	msgDownloadPDF  = i18n.Msg{En: "Download PDF", Es: "Descargar PDF", Zh: "下载 PDF", De: "PDF herunterladen", Fr: "Télécharger le PDF"}
	msgDownloadMD   = i18n.Msg{En: "Download Markdown", Es: "Descargar Markdown", Zh: "下载 Markdown", De: "Markdown herunterladen", Fr: "Télécharger le Markdown"}
	msgViewerTitle  = i18n.Msg{En: "PDF of the summary", Es: "PDF del resumen", Zh: "摘要的 PDF", De: "PDF der Zusammenfassung", Fr: "PDF du résumé"}
	msgPickViewer   = i18n.Msg{En: "Choose \"View PDF\" on a summary to see it here.", Es: "Elige «Ver PDF» en un resumen para verlo aquí.", Zh: "在摘要上选择“查看 PDF”即可在此处显示。", De: "Wähle bei einer Zusammenfassung „PDF ansehen“, um sie hier anzuzeigen.", Fr: "Choisissez « Voir le PDF » sur un résumé pour l'afficher ici."}
	msgTasksCounter = i18n.Msg{En: "tasks", Es: "tareas", Zh: "个任务", De: "Aufgaben", Fr: "tâches"}
)

var (
	msgInvalidDate  = i18n.Msg{En: "Enter a valid start and end date.", Es: "Indica una fecha de inicio y una de fin válidas.", Zh: "请输入有效的开始和结束日期。", De: "Gib ein gültiges Start- und Enddatum ein.", Fr: "Saisissez une date de début et une date de fin valides."}
	msgInvalidRange = i18n.Msg{En: "The end date must not be before the start date.", Es: "La fecha de fin no puede ser anterior a la de inicio.", Zh: "结束日期不能早于开始日期。", De: "Das Enddatum darf nicht vor dem Startdatum liegen.", Fr: "La date de fin ne peut pas précéder la date de début."}
	msgUnexpected   = i18n.Msg{En: "Something went wrong. Check the application log.", Es: "Algo ha fallado. Revisa el log de la aplicación.", Zh: "出错了。请查看应用日志。", De: "Etwas ist schiefgelaufen. Prüfe das Anwendungslog.", Fr: "Une erreur s'est produite. Consultez le journal de l'application."}
)

var (
	msgCaptureTitle    = i18n.Msg{En: "Summary block", Es: "Bloque de resumen", Zh: "摘要块", De: "Zusammenfassungsblock", Fr: "Bloc de résumé"}
	msgCaptureLabel    = i18n.Msg{En: "Capture a summary from the agent's last message (no extra tokens)", Es: "Capturar un resumen del último mensaje del agente (sin tokens extra)", Zh: "从代理的最后一条消息中捕获摘要(不额外消耗令牌)", De: "Zusammenfassung aus der letzten Nachricht des Agenten übernehmen (keine zusätzlichen Tokens)", Fr: "Capturer un résumé à partir du dernier message de l'agent (sans tokens supplémentaires)"}
	msgCaptureHelp     = i18n.Msg{En: "Off (default): the summaries are built only from the prompts of the tasks, with no AI. On: each prompt also asks the agent to end its last message with a short summary block, and the summaries use those notes, saved when the task finishes.", Es: "Desactivado (por defecto): los resúmenes se construyen solo con los prompts de las tareas, sin IA. Activado: cada prompt también pide al agente terminar su último mensaje con un bloque de resumen breve, y los resúmenes usan esas notas, guardadas al terminar la tarea.", Zh: "关闭(默认):摘要仅根据任务的提示生成,不使用 AI。开启:每条提示还会要求代理在其最后一条消息末尾附上简短的摘要块,摘要会使用这些笔记,任务完成时保存。", De: "Deaktiviert (Standard): Die Zusammenfassungen entstehen nur aus den Prompts der Aufgaben, ohne KI. Aktiviert: Jeder Prompt bittet den Agenten zusätzlich, seine letzte Nachricht mit einem kurzen Zusammenfassungsblock abzuschließen, und die Zusammenfassungen verwenden diese Notizen, die beim Abschluss der Aufgabe gespeichert werden.", Fr: "Désactivé (par défaut) : les résumés sont construits uniquement à partir des prompts des tâches, sans IA. Activé : chaque prompt demande aussi à l'agent de terminer son dernier message par un court bloc de résumé, et les résumés utilisent ces notes, enregistrées à la fin de la tâche."}
	msgCaptureReadFail = i18n.Msg{En: "The setting could not be read.", Es: "No se pudo leer la opción.", Zh: "无法读取该设置。", De: "Die Einstellung konnte nicht gelesen werden.", Fr: "Le réglage n'a pas pu être lu."}
	msgCaptureSaveFail = i18n.Msg{En: "The setting could not be saved.", Es: "No se pudo guardar la opción.", Zh: "无法保存该设置。", De: "Die Einstellung konnte nicht gespeichert werden.", Fr: "Le réglage n'a pas pu être enregistré."}
)

var (
	msgNotesTab      = i18n.Msg{En: "Notes", Es: "Notas", Zh: "笔记", De: "Notizen", Fr: "Notes"}
	msgNotesHeading  = i18n.Msg{En: "Saved notes", Es: "Notas guardadas", Zh: "已保存的笔记", De: "Gespeicherte Notizen", Fr: "Notes enregistrées"}
	msgNotesEmpty    = i18n.Msg{En: "No notes are saved for this task. Notes are only saved when the summary block switch is on and the agent ends its last message with the summary block.", Es: "Esta tarea no tiene notas guardadas. Las notas solo se guardan cuando el interruptor del bloque de resumen está activado y el agente termina su último mensaje con ese bloque.", Zh: "此任务没有保存的笔记。只有在摘要块开关打开且代理在其最后一条消息末尾附上摘要块时才会保存笔记。", De: "Für diese Aufgabe sind keine Notizen gespeichert. Notizen werden nur gespeichert, wenn der Schalter für den Zusammenfassungsblock aktiv ist und der Agent seine letzte Nachricht mit dem Zusammenfassungsblock abschließt.", Fr: "Aucune note n'est enregistrée pour cette tâche. Les notes ne sont enregistrées que si le bloc de résumé est activé et que l'agent termine son dernier message par ce bloc."}
	msgNotesRequest  = i18n.Msg{En: "Original request (fallback)", Es: "Petición original (alternativa)", Zh: "原始请求(备选)", De: "Ursprüngliche Anfrage (Ersatz)", Fr: "Demande d'origine (à défaut)"}
	msgNotesNotFound = i18n.Msg{En: "The task does not exist.", Es: "La tarea no existe.", Zh: "任务不存在。", De: "Die Aufgabe existiert nicht.", Fr: "La tâche n'existe pas."}
)

// NotesTitle is the default title of the notes tab.
func NotesTitle(ctx context.Context) string { return msgNotesTab.T(ctx) }

// CaptureReadFailedText is the message when the switch cannot be read.
func CaptureReadFailedText(ctx context.Context) string { return msgCaptureReadFail.T(ctx) }

// CaptureSaveFailedText is the message when the switch cannot be saved.
func CaptureSaveFailedText(ctx context.Context) string { return msgCaptureSaveFail.T(ctx) }

// InvalidDateText is the message for a missing or malformed date.
func InvalidDateText(ctx context.Context) string { return msgInvalidDate.T(ctx) }

// InvalidRangeText is the message for an end date before the start date.
func InvalidRangeText(ctx context.Context) string { return msgInvalidRange.T(ctx) }

// UnexpectedText is the message for a failure the user cannot act on.
func UnexpectedText(ctx context.Context) string { return msgUnexpected.T(ctx) }

// Title is the title of the summaries tab.
func Title(ctx context.Context) string { return msgTitle.T(ctx) }
