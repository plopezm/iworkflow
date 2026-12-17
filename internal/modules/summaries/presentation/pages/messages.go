// Package pages holds the templ pages of the summaries module.
package pages

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// User-facing texts of the summaries screen.
var (
	msgTitle         = i18n.Msg{En: "Summaries", Es: "Resúmenes", Zh: "摘要", De: "Zusammenfassungen", Fr: "Résumés"}
	msgIntro         = i18n.Msg{En: "Pick two dates to summarize the tasks finished or in progress in that period. With the agent switch on, an agent reads each task and writes what was asked and what was done, so generating can take a few minutes.", Es: "Elige dos fechas para resumir las tareas terminadas o a medias en ese periodo. Con el interruptor del agente activado, un agente lee cada tarea y escribe qué se pedía y qué se hizo, así que generar puede tardar unos minutos.", Zh: "选择两个日期,汇总该期间已完成或进行中的任务。开启代理开关后,代理会阅读每个任务并写出需求与解决方案,因此生成可能需要几分钟。", De: "Wähle zwei Daten, um die in diesem Zeitraum abgeschlossenen oder laufenden Aufgaben zusammenzufassen. Bei aktiviertem Agent-Schalter liest ein Agent jede Aufgabe und schreibt, was gewünscht war und was getan wurde; die Erstellung kann einige Minuten dauern.", Fr: "Choisissez deux dates pour résumer les tâches terminées ou en cours sur cette période. Avec l'interrupteur de l'agent activé, un agent lit chaque tâche et écrit ce qui était demandé et ce qui a été fait ; la génération peut prendre quelques minutes."}
	msgFrom          = i18n.Msg{En: "From", Es: "Desde", Zh: "从", De: "Von", Fr: "Du"}
	msgTo            = i18n.Msg{En: "To", Es: "Hasta", Zh: "到", De: "Bis", Fr: "Au"}
	msgGenerate      = i18n.Msg{En: "Generate summary", Es: "Generar resumen", Zh: "生成摘要", De: "Zusammenfassung erstellen", Fr: "Générer le résumé"}
	msgDone          = i18n.Msg{En: "Finished tasks", Es: "Tareas hechas", Zh: "已完成任务", De: "Abgeschlossene Aufgaben", Fr: "Tâches terminées"}
	msgInProgress    = i18n.Msg{En: "Tasks in progress", Es: "Tareas a medias", Zh: "进行中的任务", De: "Laufende Aufgaben", Fr: "Tâches en cours"}
	msgNoTasks       = i18n.Msg{En: "No tasks in this period.", Es: "No hay tareas en este periodo.", Zh: "此期间没有任务。", De: "Keine Aufgaben in diesem Zeitraum.", Fr: "Aucune tâche sur cette période."}
	msgGenerating    = i18n.Msg{En: "Generating summary…", Es: "Generando resumen…", Zh: "正在生成摘要…", De: "Zusammenfassung wird erstellt…", Fr: "Génération du résumé…"}
	msgGenerated     = i18n.Msg{En: "Summary generated", Es: "Resumen generado", Zh: "摘要已生成", De: "Zusammenfassung erstellt", Fr: "Résumé généré"}
	msgFailed        = i18n.Msg{En: "The summary could not be generated", Es: "No se pudo generar el resumen", Zh: "无法生成摘要", De: "Die Zusammenfassung konnte nicht erstellt werden", Fr: "Impossible de générer le résumé"}
	msgSaved         = i18n.Msg{En: "Generated summaries", Es: "Resúmenes generados", Zh: "已生成的摘要", De: "Erstellte Zusammenfassungen", Fr: "Résumés générés"}
	msgNoFiles       = i18n.Msg{En: "No summaries generated yet.", Es: "Aún no hay resúmenes generados.", Zh: "尚未生成摘要。", De: "Noch keine Zusammenfassungen erstellt.", Fr: "Aucun résumé généré pour l'instant."}
	msgViewPDF       = i18n.Msg{En: "View PDF", Es: "Ver PDF", Zh: "查看 PDF", De: "PDF ansehen", Fr: "Voir le PDF"}
	msgDownloadPDF   = i18n.Msg{En: "Download PDF", Es: "Descargar PDF", Zh: "下载 PDF", De: "PDF herunterladen", Fr: "Télécharger le PDF"}
	msgDownloadMD    = i18n.Msg{En: "Download Markdown", Es: "Descargar Markdown", Zh: "下载 Markdown", De: "Markdown herunterladen", Fr: "Télécharger le Markdown"}
	msgViewerTitle   = i18n.Msg{En: "PDF of the summary", Es: "PDF del resumen", Zh: "摘要的 PDF", De: "PDF der Zusammenfassung", Fr: "PDF du résumé"}
	msgPickViewer    = i18n.Msg{En: "Choose \"View PDF\" on a summary to see it here.", Es: "Elige «Ver PDF» en un resumen para verlo aquí.", Zh: "在摘要上选择“查看 PDF”即可在此处显示。", De: "Wähle bei einer Zusammenfassung „PDF ansehen“, um sie hier anzuzeigen.", Fr: "Choisissez « Voir le PDF » sur un résumé pour l'afficher ici."}
	msgDelete        = i18n.Msg{En: "Delete", Es: "Eliminar", Zh: "删除", De: "Löschen", Fr: "Supprimer"}
	msgConfirmDelete = i18n.Msg{En: "Delete the summary {name}? This cannot be undone.", Es: "¿Eliminar el resumen {name}? No se puede deshacer.", Zh: "删除摘要 {name}?此操作无法撤销。", De: "Zusammenfassung {name} löschen? Das kann nicht rückgängig gemacht werden.", Fr: "Supprimer le résumé {name} ? Cette action est irréversible."}
	msgTasksCounter  = i18n.Msg{En: "tasks", Es: "tareas", Zh: "个任务", De: "Aufgaben", Fr: "tâches"}
)

var (
	msgAgentTitle       = i18n.Msg{En: "Agent", Es: "Agente", Zh: "代理", De: "Agent", Fr: "Agent"}
	msgAgentLabel       = i18n.Msg{En: "Describe each task with an agent (uses tokens)", Es: "Describir cada tarea con un agente (consume tokens)", Zh: "用代理描述每个任务(消耗 token)", De: "Jede Aufgabe von einem Agenten beschreiben lassen (verbraucht Tokens)", Fr: "Décrire chaque tâche avec un agent (consomme des tokens)"}
	msgAgentHelp        = i18n.Msg{En: "Off (default): each task lists only its original request and no agent runs. On: an agent reads each task and writes what was asked and what was done.", Es: "Desactivado (por defecto): cada tarea muestra solo su petición original y no se ejecuta ningún agente. Activado: un agente lee cada tarea y escribe qué se pedía y qué se hizo.", Zh: "关闭(默认):每个任务只列出其原始请求,不运行代理。开启:代理会阅读每个任务,写出需求与解决方案。", De: "Aus (Standard): Jede Aufgabe zeigt nur ihre ursprüngliche Anfrage, es läuft kein Agent. An: Ein Agent liest jede Aufgabe und schreibt, was gewünscht war und was getan wurde.", Fr: "Désactivé (par défaut) : chaque tâche n'affiche que sa demande d'origine et aucun agent ne tourne. Activé : un agent lit chaque tâche et écrit ce qui était demandé et ce qui a été fait."}
	msgAgentRuntime     = i18n.Msg{En: "Agent", Es: "Agente", Zh: "代理", De: "Agent", Fr: "Agent"}
	msgAgentRuntimeDef  = i18n.Msg{En: "Default agent", Es: "Agente por defecto", Zh: "默认代理", De: "Standard-Agent", Fr: "Agent par défaut"}
	msgAgentModel       = i18n.Msg{En: "Model", Es: "Modelo", Zh: "模型", De: "Modell", Fr: "Modèle"}
	msgAgentModelDef    = i18n.Msg{En: "Default model", Es: "Modelo por defecto", Zh: "默认模型", De: "Standardmodell", Fr: "Modèle par défaut"}
	msgAgentCostHelp    = i18n.Msg{En: "Pick a simpler model and a lower effort to lower the cost of each summary. The model and effort lists depend on the agent.", Es: "Elige un modelo más sencillo y un esfuerzo menor para reducir el coste de cada resumen. Las listas de modelos y de esfuerzo dependen del agente.", Zh: "选择更简单的模型和更低的推理强度可降低每份摘要的成本。模型和强度列表取决于所选代理。", De: "Wähle ein einfacheres Modell und einen geringeren Aufwand, um die Kosten jeder Zusammenfassung zu senken. Die Listen für Modell und Aufwand hängen vom Agenten ab.", Fr: "Choisissez un modèle plus simple et un effort moindre pour réduire le coût de chaque résumé. Les listes de modèles et d'effort dépendent de l'agent."}
	msgAgentThinking    = i18n.Msg{En: "Effort", Es: "Esfuerzo", Zh: "推理强度", De: "Aufwand", Fr: "Effort"}
	msgAgentThinkingDef = i18n.Msg{En: "Default effort", Es: "Esfuerzo por defecto", Zh: "默认强度", De: "Standard-Aufwand", Fr: "Effort par défaut"}
	msgSettingReadFail  = i18n.Msg{En: "The setting could not be read.", Es: "No se pudo leer la opción.", Zh: "无法读取该选项。", De: "Die Einstellung konnte nicht gelesen werden.", Fr: "Le réglage n'a pas pu être lu."}
	msgSettingSaveFail  = i18n.Msg{En: "The setting could not be saved.", Es: "No se pudo guardar la opción.", Zh: "无法保存该选项。", De: "Die Einstellung konnte nicht gespeichert werden.", Fr: "Le réglage n'a pas pu être enregistré."}
)

var (
	msgInvalidDate  = i18n.Msg{En: "Enter a valid start and end date.", Es: "Indica una fecha de inicio y una de fin válidas.", Zh: "请输入有效的开始和结束日期。", De: "Gib ein gültiges Start- und Enddatum ein.", Fr: "Saisissez une date de début et une date de fin valides."}
	msgInvalidRange = i18n.Msg{En: "The end date must not be before the start date.", Es: "La fecha de fin no puede ser anterior a la de inicio.", Zh: "结束日期不能早于开始日期。", De: "Das Enddatum darf nicht vor dem Startdatum liegen.", Fr: "La date de fin ne peut pas précéder la date de début."}
	msgUnexpected   = i18n.Msg{En: "Something went wrong. Check the application log.", Es: "Algo ha fallado. Revisa el log de la aplicación.", Zh: "出错了。请查看应用日志。", De: "Etwas ist schiefgelaufen. Prüfe das Anwendungslog.", Fr: "Une erreur s'est produite. Consultez le journal de l'application."}
)

// SettingReadFailedText is the message when the switch cannot be read.
func SettingReadFailedText(ctx context.Context) string { return msgSettingReadFail.T(ctx) }

// SettingSaveFailedText is the message when the switch cannot be saved.
func SettingSaveFailedText(ctx context.Context) string { return msgSettingSaveFail.T(ctx) }

// InvalidDateText is the message for a missing or malformed date.
func InvalidDateText(ctx context.Context) string { return msgInvalidDate.T(ctx) }

// InvalidRangeText is the message for an end date before the start date.
func InvalidRangeText(ctx context.Context) string { return msgInvalidRange.T(ctx) }

// UnexpectedText is the message for a failure the user cannot act on.
func UnexpectedText(ctx context.Context) string { return msgUnexpected.T(ctx) }

// Title is the title of the summaries tab.
func Title(ctx context.Context) string { return msgTitle.T(ctx) }
