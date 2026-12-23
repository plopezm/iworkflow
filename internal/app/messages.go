package app

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// Texts of the shell and of the placeholders the composition root owns. The module texts live in
// their own presentation packages.
var (
	msgImagePreview       = i18n.Msg{En: "Image", Es: "Imagen", Zh: "图片", De: "Bild", Fr: "Image"}
	msgBrand              = i18n.Msg{En: "iworkflow", Es: "iworkflow", Zh: "iworkflow", De: "iworkflow", Fr: "iworkflow"}
	msgGroupProjects      = i18n.Msg{En: "Projects", Es: "Proyectos", Zh: "项目", De: "Projekte", Fr: "Projets"}
	msgGroupDocumentation = i18n.Msg{En: "Documentation", Es: "Documentación", Zh: "文档", De: "Dokumentation", Fr: "Documentation"}
	msgGroupSystem        = i18n.Msg{En: "System", Es: "Sistema", Zh: "系统", De: "System", Fr: "Système"}
	msgNavigationMore     = i18n.Msg{En: "More navigation", Es: "Más navegación", Zh: "更多导航", De: "Weitere Navigation", Fr: "Autre navigation"}
	msgNavigation         = i18n.Msg{En: "Navigation", Es: "Navegación", Zh: "导航", De: "Navigation", Fr: "Navigation"}
	msgEmptyGroup         = i18n.Msg{En: "This group has no tabs. Open one:", Es: "Este grupo no tiene pestañas. Abre una:", Zh: "此分组没有标签页。请打开一个：", De: "Diese Gruppe hat keine Tabs. Öffne einen:", Fr: "Ce groupe n'a aucun onglet. Ouvrez-en un :"}
	msgNotMigrated        = i18n.Msg{En: "This screen has not been migrated to the Go server yet.", Es: "Esta pantalla todavía no se ha migrado al servidor Go.", Zh: "此页面尚未迁移到 Go 服务器。", De: "Dieser Bereich wurde noch nicht auf den Go-Server migriert.", Fr: "Cet écran n'a pas encore été migré vers le serveur Go."}
	msgResources          = i18n.Msg{En: "Resources", Es: "Recursos", Zh: "资源", De: "Ressourcen", Fr: "Ressources"}
	msgSettingsLang       = i18n.Msg{En: "Language", Es: "Idioma", Zh: "语言", De: "Sprache", Fr: "Langue"}
	msgSettingsEngram     = i18n.Msg{En: "Engram", Es: "Engram", Zh: "Engram", De: "Engram", Fr: "Engram"}
	msgSettingsRelay      = i18n.Msg{En: "Relay nodes", Es: "Nodos relay", Zh: "中继节点", De: "Relay-Knoten", Fr: "Nœuds relais"}
	msgSettingsTerminal   = i18n.Msg{En: "Terminal", Es: "Terminal", Zh: "终端", De: "Terminal", Fr: "Terminal"}
	msgSettingsAppearance = i18n.Msg{En: "Appearance", Es: "Apariencia", Zh: "外观", De: "Darstellung", Fr: "Apparence"}
	msgSettingsNet        = i18n.Msg{En: "Network", Es: "Red", Zh: "网络", De: "Netzwerk", Fr: "Réseau"}
	msgTitleTasks         = i18n.Msg{En: "Task", Es: "Tarea", Zh: "任务", De: "Aufgabe", Fr: "Tâches"}
)

// navGroupTitle is the translated header of a sidebar accordion.
func navGroupTitle(ctx context.Context, group navGroup) string {
	switch group {
	case navProjects:
		return msgGroupProjects.T(ctx)
	case navDocumentation:
		return msgGroupDocumentation.T(ctx)
	case navSystem:
		return msgGroupSystem.T(ctx)
	}
	return ""
}
