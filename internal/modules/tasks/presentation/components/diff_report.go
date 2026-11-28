package components

import (
	"context"
	"strings"

	"github.com/a-h/templ"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Texts of the printable diff report, copied from the Rust report (src/modules/tasks/presentation/components/diff_report.rs).
var (
	msgSaveAsPDF           = i18n.Msg{En: "Save as PDF", Es: "Guardar como PDF", Zh: "另存为 PDF", De: "Als PDF speichern", Fr: "Enregistrer en PDF"}
	msgReportClose         = i18n.Msg{En: "Close", Es: "Cerrar", Zh: "关闭", De: "Schließen", Fr: "Fermer"}
	msgReportCommits       = i18n.Msg{En: "Commits ({n})", Es: "Commits ({n})", Zh: "提交（{n}）", De: "Commits ({n})", Fr: "Commits ({n})"}
	msgReportSummary       = i18n.Msg{En: "Summary", Es: "Resumen", Zh: "摘要", De: "Zusammenfassung", Fr: "Résumé"}
	msgReportOverview      = i18n.Msg{En: "Overview", Es: "Resumen general", Zh: "总览", De: "Überblick", Fr: "Vue d’ensemble"}
	msgReportChangesByFile = i18n.Msg{En: "Changes by file", Es: "Cambios por fichero", Zh: "按文件划分的更改", De: "Änderungen pro Datei", Fr: "Modifications par fichier"}
	msgReportProgressTitle = i18n.Msg{En: "Generating PDF", Es: "Generando PDF", Zh: "正在生成 PDF", De: "PDF wird erstellt", Fr: "Génération du PDF"}
	msgReportWaiting       = i18n.Msg{En: "The agent is writing the overview of the changes. The notes appear over the changes as they are written; if you cancel, the explanation is discarded.", Es: "El agente está redactando el resumen de los cambios. Las notas aparecen sobre los cambios según se escriben; si cancelas, la explicación se descarta.", Zh: "智能体正在撰写更改的总览。说明会随着撰写逐条出现在更改上方；如果取消，说明将被丢弃。", De: "Der Agent verfasst den Überblick über die Änderungen. Die Hinweise erscheinen über den Änderungen, sobald sie geschrieben sind; wenn du abbrichst, wird die Erklärung verworfen.", Fr: "L’agent rédige la vue d’ensemble des modifications. Les notes apparaissent au-dessus des modifications au fur et à mesure ; si vous annulez, l’explication est abandonnée."}
	msgReportFilesFailed   = i18n.Msg{En: "{n} files could not be explained", Es: "{n} ficheros no se han podido explicar", Zh: "{n} 个文件无法生成说明", De: "{n} Dateien konnten nicht erklärt werden", Fr: "{n} fichiers n’ont pas pu être expliqués"}
	msgReportProgress      = i18n.Msg{En: "{done} of {total} files", Es: "{done} de {total} ficheros", Zh: "{done} / {total} 个文件", De: "{done} von {total} Dateien", Fr: "{done} sur {total} fichiers"}
)

// lineClass is the CSS class of one line of a unified patch: the header of the file, the header of the hunk, the
// added, removed and context lines.
func lineClass(line string) string {
	switch {
	case strings.HasPrefix(line, "diff --git"):
		return "diff-file"
	case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
		return "diff-meta"
	case strings.HasPrefix(line, "@@"):
		return "diff-hunk"
	case strings.HasPrefix(line, "+"):
		return "diff-add"
	case strings.HasPrefix(line, "-"):
		return "diff-del"
	default:
		return "diff-ctx"
	}
}

// diffReportCancelAttrs returns the htmx attributes that close the report: they answer the diff view region that
// renders it, so the overlay of the report swaps back to the diff. The close also cancels the explanation.
func diffReportCancelAttrs(taskID string, scope string, layout state.DiffLayout) templ.Attributes {
	return templ.Attributes{
		"hx-get":    state.DiffReportPath(taskID, scope, "close", layout),
		"hx-target": "#" + state.DiffViewRegionID(scope),
		"hx-swap":   "outerHTML",
	}
}

// diffReportPollAttrs returns the htmx attributes that ask again for the progress of the explanation. The answer is
// the diff view region, which morphs in place: the region and the controls stay, and only their content changes, so
// an open menu or the focus survive the refresh. The element that polls is replaced with the region, so the polling
// stops with the wait.
func diffReportPollAttrs(taskID string, scope string, layout state.DiffLayout) templ.Attributes {
	return templ.Attributes{
		"hx-get":     state.DiffReportPollPath(taskID, scope, layout),
		"hx-trigger": "every 2s",
		"hx-target":  "#" + state.DiffViewRegionID(scope),
		"hx-swap":    "morph:outerHTML",
		"hx-sync":    "this:replace",
	}
}

// diffReportProgressTitle is the title of the progress dialog of the report.
func diffReportProgressTitle(ctx context.Context) string {
	return msgReportProgressTitle.T(ctx)
}

// diffReportProgressMessage is the message of the progress dialog of the report, shown while the overview is written.
func diffReportProgressMessage(ctx context.Context) string {
	return msgReportWaiting.T(ctx)
}

// reportProgressText counts the files explained so far, out of the files of the patch.
func reportProgressText(ctx context.Context, explanation state.Explanation) string {
	return msgReportProgress.Fmt(ctx, map[string]string{"done": countText(explanation.Done), "total": countText(explanation.Total)})
}

// reportFilesFailedText says how many files have no explanation because their call failed or timed out.
func reportFilesFailedText(ctx context.Context, explanation state.Explanation) string {
	return msgReportFilesFailed.Fmt(ctx, map[string]string{"n": countText(explanation.FilesFailed)})
}
