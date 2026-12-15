// Package pages holds the templ pages of the summaries module.
package pages

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// User-facing texts of the summaries screen.
var (
	msgTitle        = i18n.Msg{En: "Summaries", Es: "Resúmenes", Zh: "摘要", De: "Zusammenfassungen", Fr: "Résumés"}
	msgIntro        = i18n.Msg{En: "Pick two dates to summarize the tasks finished or in progress in that period.", Es: "Elige dos fechas para resumir las tareas terminadas o a medias en ese periodo.", Zh: "选择两个日期,汇总该期间已完成或进行中的任务。", De: "Wähle zwei Daten, um die in diesem Zeitraum abgeschlossenen oder laufenden Aufgaben zusammenzufassen.", Fr: "Choisissez deux dates pour résumer les tâches terminées ou en cours sur cette période."}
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

// InvalidDateText is the message for a missing or malformed date.
func InvalidDateText(ctx context.Context) string { return msgInvalidDate.T(ctx) }

// InvalidRangeText is the message for an end date before the start date.
func InvalidRangeText(ctx context.Context) string { return msgInvalidRange.T(ctx) }

// UnexpectedText is the message for a failure the user cannot act on.
func UnexpectedText(ctx context.Context) string { return msgUnexpected.T(ctx) }

// Title is the title of the summaries tab.
func Title(ctx context.Context) string { return msgTitle.T(ctx) }
