package components

import "iworkflow/internal/core/i18n"

// Texts of the run-on selector of a task, the field of the advanced options that picks the irelay node it runs on.
var (
	msgRunOn           = i18n.Msg{En: "Run on", Es: "Ejecutar en", Zh: "运行位置", De: "Ausführen auf", Fr: "Exécuter sur"}
	msgThisPC          = i18n.Msg{En: "This PC", Es: "Este PC", Zh: "本机", De: "Dieser PC", Fr: "Ce PC"}
	msgNodeUnavailable = i18n.Msg{En: "not available", Es: "no disponible", Zh: "不可用", De: "nicht verfügbar", Fr: "non disponible"}
)
