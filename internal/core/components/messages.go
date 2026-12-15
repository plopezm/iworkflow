package components

import "iworkflow/internal/core/i18n"

// User-facing texts of the shared components. Each one copies the Rust `Msg` constant of the
// same component (src/core/components/*.rs) so every language keeps the original wording.
var (
	msgLoading = i18n.Msg{En: "Loading", Es: "Cargando", Zh: "加载中", De: "Wird geladen", Fr: "Chargement"}

	msgLoadFailed = i18n.Msg{En: "Could not load this tab", Es: "No se pudo cargar esta pestaña", Zh: "无法加载此标签页", De: "Dieser Tab konnte nicht geladen werden", Fr: "Impossible de charger cet onglet"}

	msgCancel  = i18n.Msg{En: "Cancel", Es: "Cancelar", Zh: "取消", De: "Abbrechen", Fr: "Annuler"}
	msgConfirm = i18n.Msg{En: "Confirm", Es: "Confirmar", Zh: "确认", De: "Bestätigen", Fr: "Confirmer"}
	msgClose   = i18n.Msg{En: "Close", Es: "Cerrar", Zh: "关闭", De: "Schließen", Fr: "Fermer"}

	msgInProgress = i18n.Msg{En: "In progress", Es: "En curso", Zh: "进行中", De: "Läuft", Fr: "En cours"}

	msgCloseNotification = i18n.Msg{
		En: "Close notification",
		Es: "Cerrar notificación",
		Zh: "关闭通知",
		De: "Benachrichtigung schließen",
		Fr: "Fermer la notification",
	}

	msgFileContent = i18n.Msg{En: "File content", Es: "Contenido del fichero", Zh: "文件内容", De: "Dateiinhalt", Fr: "Contenu du fichier"}

	msgThemeLight = i18n.Msg{En: "☀ Light", Es: "☀ Claro", Zh: "☀ 浅色", De: "☀ Hell", Fr: "☀ Clair"}
	msgThemeDark  = i18n.Msg{En: "☾ Dark", Es: "☾ Oscuro", Zh: "☾ 深色", De: "☾ Dunkel", Fr: "☾ Sombre"}
	msgThemeAuto  = i18n.Msg{En: "Auto", Es: "Auto", Zh: "自动", De: "Auto", Fr: "Auto"}
	msgTheme      = i18n.Msg{En: "Theme", Es: "Tema", Zh: "主题", De: "Design", Fr: "Thème"}

	msgLanguageTitle = i18n.Msg{En: "Language", Es: "Idioma", Zh: "语言", De: "Sprache", Fr: "Langue"}
	msgLanguageHelp  = i18n.Msg{
		En: "Language of the interface. The page reloads to apply the change.",
		Es: "Idioma de la interfaz. La página se recarga para aplicar el cambio.",
		Zh: "界面语言。更改后页面将重新加载。",
		De: "Sprache der Oberfläche. Die Seite wird neu geladen, um die Änderung zu übernehmen.",
		Fr: "Langue de l'interface. La page se recharge pour appliquer le changement.",
	}
	msgPromptTitle = i18n.Msg{
		En: "Choose your language",
		Es: "Elige tu idioma",
		Zh: "选择你的语言",
		De: "Wähle deine Sprache",
		Fr: "Choisissez votre langue",
	}
	msgPromptHelp = i18n.Msg{
		En: "You can change it later in Settings.",
		Es: "Puedes cambiarlo más tarde en Configuración.",
		Zh: "之后可以在“设置”中更改。",
		De: "Du kannst dies später in den Einstellungen ändern.",
		Fr: "Vous pourrez le modifier plus tard dans les Paramètres.",
	}

	msgClosePanel    = i18n.Msg{En: "Close panel", Es: "Cerrar panel", Zh: "关闭面板", De: "Bereich schließen", Fr: "Fermer le panneau"}
	msgCollapsePanel = i18n.Msg{En: "Collapse panel", Es: "Colapsar panel", Zh: "折叠面板", De: "Bereich einklappen", Fr: "Réduire le panneau"}
	msgExpandPanel   = i18n.Msg{En: "Expand panel", Es: "Expandir panel", Zh: "展开面板", De: "Bereich ausklappen", Fr: "Développer le panneau"}
	msgResizePanel   = i18n.Msg{En: "Resize panel", Es: "Cambiar el ancho del panel", Zh: "调整面板宽度", De: "Bereichsbreite ändern", Fr: "Redimensionner le panneau"}
	msgHideSidebar   = i18n.Msg{En: "Hide sidebar", Es: "Ocultar barra lateral", Zh: "隐藏侧边栏", De: "Seitenleiste ausblenden", Fr: "Masquer la barre latérale"}
	msgShowSidebar   = i18n.Msg{En: "Show sidebar", Es: "Mostrar barra lateral", Zh: "显示侧边栏", De: "Seitenleiste einblenden", Fr: "Afficher la barre latérale"}
	msgSidebar       = i18n.Msg{En: "Sidebar", Es: "Barra lateral", Zh: "侧边栏", De: "Seitenleiste", Fr: "Barre latérale"}
	msgMoreActions   = i18n.Msg{En: "More actions", Es: "Más acciones", Zh: "更多操作", De: "Weitere Aktionen", Fr: "Plus d'actions"}
	msgNeedsAttn     = i18n.Msg{En: "Needs attention", Es: "Necesita atención", Zh: "需要关注", De: "Erfordert Aufmerksamkeit", Fr: "Nécessite votre attention"}
)

// Texts of the Markdown Code | Rendered switch.
var (
	msgMarkdownView          = i18n.Msg{En: "Markdown view", Es: "Vista de Markdown", Zh: "Markdown 视图", De: "Markdown-Ansicht", Fr: "Affichage Markdown"}
	msgMarkdownCode          = i18n.Msg{En: "Code", Es: "Código", Zh: "代码", De: "Code", Fr: "Code"}
	msgMarkdownPreviewFailed = i18n.Msg{En: "The rendered view could not be loaded. Switch to Code and back to retry.", Es: "No se pudo cargar la vista renderizada. Cambia a Código y vuelve para reintentar.", Zh: "无法加载渲染视图。切换到代码后再切换回来即可重试。", De: "Die gerenderte Ansicht konnte nicht geladen werden. Wechsle zu Code und zurück, um es erneut zu versuchen.", Fr: "Impossible de charger l’affichage rendu. Passez à Code puis revenez pour réessayer."}
	msgMarkdownRendered      = i18n.Msg{En: "Rendered", Es: "Renderizado", Zh: "渲染", De: "Gerendert", Fr: "Rendu"}
)

// Texts of the file editor (file_editor.templ).
var (
	msgSave           = i18n.Msg{En: "Save", Es: "Guardar", Zh: "保存", De: "Speichern", Fr: "Enregistrer"}
	msgDiscard        = i18n.Msg{En: "Discard", Es: "Descartar", Zh: "放弃", De: "Verwerfen", Fr: "Abandonner"}
	msgReloadFromDisk = i18n.Msg{En: "Reload from disk", Es: "Recargar desde disco", Zh: "从磁盘重新加载", De: "Von Festplatte neu laden", Fr: "Recharger depuis le disque"}
	msgUnsavedChanges = i18n.Msg{En: "Unsaved changes", Es: "Cambios sin guardar", Zh: "未保存的更改", De: "Nicht gespeicherte Änderungen", Fr: "Modifications non enregistrées"}
)
