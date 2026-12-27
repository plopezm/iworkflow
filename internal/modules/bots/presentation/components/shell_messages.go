package components

import "iworkflow/internal/core/i18n"

// Messages of the shell of the bots screens: the global section row and the bot's header and tab row.
var (
	msgSectionsLabel     = bilingual("Bots sections", "Secciones de bots")
	msgBotTabsLabel      = bilingual("Bot tabs", "Pestañas del bot")
	msgMyBots            = bilingual("My bots", "Mis bots")
	msgBackToBotsTab     = i18n.Msg{En: "‹ Bots", Es: "‹ Bots", Zh: "‹ Bots", De: "‹ Bots", Fr: "‹ Bots"}
	msgBotTabKnowledge   = bilingual("Knowledge", "Conocimiento")
	msgBotTabAutomations = bilingual("Automations", "Automatizaciones")
	msgBotTabConnections = bilingual("Connections", "Conexiones")
	msgBotTabHistory     = bilingual("History", "Historial")
	msgBotTabSettings    = bilingual("Settings", "Ajustes")
)
