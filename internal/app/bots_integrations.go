package app

import botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"

// botIntegrations lists the external integrations the bots can act on through the integrations tool. Adding one means adding
// its adapter here and nowhere else: the tool itself does not change. The bots module reaches each feature only through this
// list, never by importing it.
func botIntegrations() []botsoutbound.Integration {
	return []botsoutbound.Integration{}
}
