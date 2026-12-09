package components

import "iworkflow/internal/core/i18n"

// msgLoading is the placeholder of the lazy task panel while its body is read. It copies the Rust
// constant of the same meaning (LOADING in task_merge_request_panel.rs).
var msgLoading = i18n.Msg{En: "Loading…", Es: "Cargando…", Zh: "加载中…", De: "Wird geladen…", Fr: "Chargement…"}

// msgPrimaryProject badges the primary project in the merge request tab of a multi-project task. It copies the
// label of the task form (tasks/presentation/components), which this package cannot import.
var msgPrimaryProject = i18n.Msg{En: "Main project", Es: "Proyecto principal", Zh: "主项目", De: "Hauptprojekt", Fr: "Projet principal"}
