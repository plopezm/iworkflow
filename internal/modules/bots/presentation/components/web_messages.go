package components

import (
	"context"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Messages of the web search screen and of the network exceptions of a bot. The other languages repeat the English text
// until they are translated.
var (
	msgTabWebSearch         = i18n.Msg{En: "Web search", Es: "Búsqueda web", Zh: "Web search", De: "Web search", Fr: "Web search"}
	msgWebTitle             = i18n.Msg{En: "Web search", Es: "Búsqueda web", Zh: "Web search", De: "Web search", Fr: "Web search"}
	msgWebIntro             = i18n.Msg{En: "Where the bots' web_search tool searches. Without a saved provider, the bots search with a local SearXNG that iWorkflow runs while a bot has web search; saving a provider replaces it. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", Es: "Dónde busca la herramienta web_search de los bots. Sin proveedor guardado, los bots buscan con una SearXNG local que iWorkflow ejecuta mientras un bot tenga búsqueda web; guardar un proveedor la sustituye. La clave se guarda y no vuelve a mostrarse: deja el campo vacío para conservarla. Una clave guardada solo se envía al proveedor y a la dirección para los que se escribió.", Zh: "Where the bots' web_search tool searches. Without a saved provider, the bots search with a local SearXNG that iWorkflow runs while a bot has web search; saving a provider replaces it. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", De: "Where the bots' web_search tool searches. Without a saved provider, the bots search with a local SearXNG that iWorkflow runs while a bot has web search; saving a provider replaces it. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", Fr: "Where the bots' web_search tool searches. Without a saved provider, the bots search with a local SearXNG that iWorkflow runs while a bot has web search; saving a provider replaces it. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for."}
	msgWebStatusOn          = i18n.Msg{En: "On", Es: "Activa", Zh: "On", De: "On", Fr: "On"}
	msgWebStatusOff         = i18n.Msg{En: "Off: the bots cannot search the web.", Es: "Desactivada: los bots no pueden buscar en la web.", Zh: "Off: the bots cannot search the web.", De: "Off: the bots cannot search the web.", Fr: "Off: the bots cannot search the web."}
	msgWebStatusAuto        = i18n.Msg{En: "Automatic: while a bot has web search, the bots search with a local SearXNG that iWorkflow runs for them.", Es: "Automática: mientras un bot tenga búsqueda web, los bots buscan con una SearXNG local que iWorkflow ejecuta para ellos.", Zh: "Automatic: while a bot has web search, the bots search with a local SearXNG that iWorkflow runs for them.", De: "Automatic: while a bot has web search, the bots search with a local SearXNG that iWorkflow runs for them.", Fr: "Automatic: while a bot has web search, the bots search with a local SearXNG that iWorkflow runs for them."}
	msgWebManagedUnused     = i18n.Msg{En: "The local SearXNG is not used while a provider is saved.", Es: "La SearXNG local no se usa mientras haya un proveedor guardado.", Zh: "The local SearXNG is not used while a provider is saved.", De: "The local SearXNG is not used while a provider is saved.", Fr: "The local SearXNG is not used while a provider is saved."}
	msgWebProvider          = i18n.Msg{En: "Provider", Es: "Proveedor", Zh: "Provider", De: "Provider", Fr: "Provider"}
	msgWebAddress           = i18n.Msg{En: "Address", Es: "Dirección", Zh: "Address", De: "Address", Fr: "Address"}
	msgWebAddressHint       = i18n.Msg{En: "Required for SearXNG: it replaces the local instance. Optional for the hosted providers.", Es: "Obligatoria en SearXNG: sustituye a la instancia local. Opcional en los proveedores en la nube.", Zh: "Required for SearXNG: it replaces the local instance. Optional for the hosted providers.", De: "Required for SearXNG: it replaces the local instance. Optional for the hosted providers.", Fr: "Required for SearXNG: it replaces the local instance. Optional for the hosted providers."}
	msgInstanceOff          = i18n.Msg{En: "Local SearXNG: not running. It runs only while a bot has web search and no provider is saved.", Es: "SearXNG local: parada. Solo funciona mientras un bot tenga búsqueda web y no haya un proveedor guardado.", Zh: "Local SearXNG: not running. It runs only while a bot has web search and no provider is saved.", De: "Local SearXNG: not running. It runs only while a bot has web search and no provider is saved.", Fr: "Local SearXNG: not running. It runs only while a bot has web search and no provider is saved."}
	msgInstanceNotEnabled   = i18n.Msg{En: "Local SearXNG: not enabled. It is installed only after you turn it on; then it runs while a bot has web search and no provider is saved.", Es: "SearXNG local: no activada. Solo se instala si la activas; después corre mientras un bot tenga búsqueda web y no haya un proveedor guardado.", Zh: "Local SearXNG: not enabled. It is installed only after you turn it on; then it runs while a bot has web search and no provider is saved.", De: "Local SearXNG: not enabled. It is installed only after you turn it on; then it runs while a bot has web search and no provider is saved.", Fr: "Local SearXNG: not enabled. It is installed only after you turn it on; then it runs while a bot has web search and no provider is saved."}
	msgWebLocalOn           = i18n.Msg{En: "Turn on the local search", Es: "Activar la búsqueda local", Zh: "Turn on the local search", De: "Turn on the local search", Fr: "Turn on the local search"}
	msgWebLocalOff          = i18n.Msg{En: "Turn off the local search", Es: "Desactivar la búsqueda local", Zh: "Turn off the local search", De: "Turn off the local search", Fr: "Turn off the local search"}
	msgWebConfirmLocalOff   = i18n.Msg{En: "Turn off the local search? The bots cannot search the web until you turn it on again. A running install or instance stops.", Es: "¿Desactivar la búsqueda local? Los bots no podrán buscar en la web hasta que la vuelvas a activar. Una instalación o instancia en curso se detiene.", Zh: "Turn off the local search? The bots cannot search the web until you turn it on again. A running install or instance stops.", De: "Turn off the local search? The bots cannot search the web until you turn it on again. A running install or instance stops.", Fr: "Turn off the local search? The bots cannot search the web until you turn it on again. A running install or instance stops."}
	msgWebLocalEnabled      = i18n.Msg{En: "Local search turned on. It installs the first time a bot needs it.", Es: "Búsqueda local activada. Se instala la primera vez que un bot la necesite.", Zh: "Local search turned on. It installs the first time a bot needs it.", De: "Local search turned on. It installs the first time a bot needs it.", Fr: "Local search turned on. It installs the first time a bot needs it."}
	msgWebLocalDisabled     = i18n.Msg{En: "Local search turned off.", Es: "Búsqueda local desactivada.", Zh: "Local search turned off.", De: "Local search turned off.", Fr: "Local search turned off."}
	msgInstanceDisabled     = i18n.Msg{En: "Local SearXNG: disabled, because IWF_SEARXNG is set to off.", Es: "SearXNG local: desactivada, porque IWF_SEARXNG está en off.", Zh: "Local SearXNG: disabled, because IWF_SEARXNG is set to off.", De: "Local SearXNG: disabled, because IWF_SEARXNG is set to off.", Fr: "Local SearXNG: disabled, because IWF_SEARXNG is set to off."}
	msgInstanceInstalling   = i18n.Msg{En: "Local SearXNG: installing. The first time, it downloads its pinned release.", Es: "SearXNG local: instalando. La primera vez descarga su versión fijada.", Zh: "Local SearXNG: installing. The first time, it downloads its pinned release.", De: "Local SearXNG: installing. The first time, it downloads its pinned release.", Fr: "Local SearXNG: installing. The first time, it downloads its pinned release."}
	msgInstanceStarting     = i18n.Msg{En: "Local SearXNG: starting.", Es: "SearXNG local: arrancando.", Zh: "Local SearXNG: starting.", De: "Local SearXNG: starting.", Fr: "Local SearXNG: starting."}
	msgInstanceRunning      = i18n.Msg{En: "Local SearXNG: running at {url}.", Es: "SearXNG local: en marcha en {url}.", Zh: "Local SearXNG: running at {url}.", De: "Local SearXNG: running at {url}.", Fr: "Local SearXNG: running at {url}."}
	msgInstanceFailed       = i18n.Msg{En: "Local SearXNG: failed: {detail}. It is tried again later.", Es: "SearXNG local: ha fallado: {detail}. Se volverá a intentar más tarde.", Zh: "Local SearXNG: failed: {detail}. It is tried again later.", De: "Local SearXNG: failed: {detail}. It is tried again later.", Fr: "Local SearXNG: failed: {detail}. It is tried again later."}
	msgWebBackToAuto        = i18n.Msg{En: "Use the automatic local search", Es: "Usar la búsqueda local automática", Zh: "Use the automatic local search", De: "Use the automatic local search", Fr: "Use the automatic local search"}
	msgWebConfirmBackToAuto = i18n.Msg{En: "Stop using this provider and go back to the automatic local search for every bot?", Es: "¿Dejar de usar este proveedor y volver a la búsqueda local automática para todos los bots?", Zh: "Stop using this provider and go back to the automatic local search for every bot?", De: "Stop using this provider and go back to the automatic local search for every bot?", Fr: "Stop using this provider and go back to the automatic local search for every bot?"}
	msgWebAutoRestored      = i18n.Msg{En: "Back to the automatic local search.", Es: "Vuelta a la búsqueda local automática.", Zh: "Back to the automatic local search.", De: "Back to the automatic local search.", Fr: "Back to the automatic local search."}
	msgWebKey               = i18n.Msg{En: "API key", Es: "Clave de API", Zh: "API key", De: "API key", Fr: "API key"}
	msgWebKeyStored         = i18n.Msg{En: "A key is stored. Leave the field empty to keep it.", Es: "Hay una clave guardada. Deja el campo vacío para conservarla.", Zh: "A key is stored. Leave the field empty to keep it.", De: "A key is stored. Leave the field empty to keep it.", Fr: "A key is stored. Leave the field empty to keep it."}
	msgWebNoKey             = i18n.Msg{En: "No key is stored. SearXNG takes none.", Es: "No hay ninguna clave guardada. SearXNG no usa clave.", Zh: "No key is stored. SearXNG takes none.", De: "No key is stored. SearXNG takes none.", Fr: "No key is stored. SearXNG takes none."}
	msgWebClearKey          = i18n.Msg{En: "Remove the stored key", Es: "Quitar la clave guardada", Zh: "Remove the stored key", De: "Remove the stored key", Fr: "Remove the stored key"}
	msgWebSave              = i18n.Msg{En: "Save", Es: "Guardar", Zh: "Save", De: "Save", Fr: "Save"}
	msgWebTurnOff           = i18n.Msg{En: "Turn web search off", Es: "Desactivar la búsqueda web", Zh: "Turn web search off", De: "Turn web search off", Fr: "Turn web search off"}
	msgWebConfirmOff        = i18n.Msg{En: "Turn web search off for every bot?", Es: "¿Desactivar la búsqueda web para todos los bots?", Zh: "Turn web search off for every bot?", De: "Turn web search off for every bot?", Fr: "Turn web search off for every bot?"}
	msgWebSaved             = i18n.Msg{En: "Web search saved.", Es: "Búsqueda web guardada.", Zh: "Web search saved.", De: "Web search saved.", Fr: "Web search saved."}
	msgWebDeleted           = i18n.Msg{En: "Web search is off.", Es: "La búsqueda web está desactivada.", Zh: "Web search is off.", De: "Web search is off.", Fr: "Web search is off."}
	msgProviderSearXNG      = i18n.Msg{En: "SearXNG (your own instance)", Es: "SearXNG (tu propia instancia)", Zh: "SearXNG (your own instance)", De: "SearXNG (your own instance)", Fr: "SearXNG (your own instance)"}
	msgProviderBrave        = i18n.Msg{En: "Brave Search", Es: "Brave Search", Zh: "Brave Search", De: "Brave Search", Fr: "Brave Search"}
	msgProviderTavily       = i18n.Msg{En: "Tavily", Es: "Tavily", Zh: "Tavily", De: "Tavily", Fr: "Tavily"}
	msgProviderExa          = i18n.Msg{En: "Exa", Es: "Exa", Zh: "Exa", De: "Exa", Fr: "Exa"}
	msgExceptionsTitle      = i18n.Msg{En: "Network exceptions", Es: "Excepciones de red", Zh: "Network exceptions", De: "Network exceptions", Fr: "Network exceptions"}
	msgExceptionsIntro      = i18n.Msg{En: "Hosts of the local network this bot may reach with web_fetch and http_request. The machine itself is never allowed: loopback, its own addresses, and names that resolve to them are refused.", Es: "Hosts de la red local que este bot puede usar con web_fetch y http_request. La propia máquina nunca está permitida: se rechazan el loopback, sus direcciones y los nombres que resuelvan a ellas.", Zh: "Hosts of the local network this bot may reach with web_fetch and http_request. The machine itself is never allowed: loopback, its own addresses, and names that resolve to them are refused.", De: "Hosts of the local network this bot may reach with web_fetch and http_request. The machine itself is never allowed: loopback, its own addresses, and names that resolve to them are refused.", Fr: "Hosts of the local network this bot may reach with web_fetch and http_request. The machine itself is never allowed: loopback, its own addresses, and names that resolve to them are refused."}
	msgNoExceptions         = i18n.Msg{En: "No exceptions: the bot reaches no private network.", Es: "Sin excepciones: el bot no alcanza ninguna red privada.", Zh: "No exceptions: the bot reaches no private network.", De: "No exceptions: the bot reaches no private network.", Fr: "No exceptions: the bot reaches no private network."}
	msgExceptionHost        = i18n.Msg{En: "Host", Es: "Host", Zh: "Host", De: "Host", Fr: "Host"}
	msgExceptionPort        = i18n.Msg{En: "Port (0 = any)", Es: "Puerto (0 = cualquiera)", Zh: "Port (0 = any)", De: "Port (0 = any)", Fr: "Port (0 = any)"}
	msgExceptionAdd         = i18n.Msg{En: "Add exception", Es: "Añadir excepción", Zh: "Add exception", De: "Add exception", Fr: "Add exception"}
	msgAnyPort              = i18n.Msg{En: "any port", Es: "cualquier puerto", Zh: "any port", De: "any port", Fr: "any port"}
	msgExceptionAdded       = i18n.Msg{En: "Exception added.", Es: "Excepción añadida.", Zh: "Exception added.", De: "Exception added.", Fr: "Exception added."}
	msgExceptionDeleted     = i18n.Msg{En: "Exception removed.", Es: "Excepción eliminada.", Zh: "Exception removed.", De: "Exception removed.", Fr: "Exception removed."}
	msgExceptionPortInvalid = i18n.Msg{En: "The port must be a number from 0 to 65535.", Es: "El puerto debe ser un número de 0 a 65535.", Zh: "The port must be a number from 0 to 65535.", De: "The port must be a number from 0 to 65535.", Fr: "The port must be a number from 0 to 65535."}
	msgConfirmDeleteExcept  = i18n.Msg{En: "Remove this exception?", Es: "¿Eliminar esta excepción?", Zh: "Remove this exception?", De: "Remove this exception?", Fr: "Remove this exception?"}
)

// webProviderOptions are the search providers, in display order.
func webProviderOptions(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "searxng", Label: msgProviderSearXNG.T(ctx)},
		{Value: "brave", Label: msgProviderBrave.T(ctx)},
		{Value: "tavily", Label: msgProviderTavily.T(ctx)},
		{Value: "exa", Label: msgProviderExa.T(ctx)},
	}
}

// managedOn reports whether the managed search instance is in use at all. Off by IWF_SEARXNG, it is not, and the screen says
// nothing about it.
func managedOn(instance state.SearchInstance) bool {
	return instance.Phase != state.SearchDisabled
}

// instanceLabel is the state of the managed search instance in words, with its address or its failure when it has one.
func instanceLabel(ctx context.Context, instance state.SearchInstance) string {
	switch instance.Phase {
	case state.SearchInstalling:
		return msgInstanceInstalling.T(ctx)
	case state.SearchStarting:
		return msgInstanceStarting.T(ctx)
	case state.SearchRunning:
		return msgInstanceRunning.Fmt(ctx, map[string]string{"url": instance.URL})
	case state.SearchFailed:
		return msgInstanceFailed.Fmt(ctx, map[string]string{"detail": instance.Detail})
	case state.SearchDisabled:
		return msgInstanceDisabled.T(ctx)
	case state.SearchNotEnabled:
		return msgInstanceNotEnabled.T(ctx)
	default:
		return msgInstanceOff.T(ctx)
	}
}

// autoOn reports whether the automatic search is in use: the managed instance is there and the user has said yes. Without the
// yes nothing runs, so going back to the automatic search means nothing.
func autoOn(instance state.SearchInstance) bool {
	return managedOn(instance) && instance.Phase != state.SearchNotEnabled
}

// localToggle is the button that turns the managed search instance on when it is not enabled, and off otherwise.
func localToggle(ctx context.Context, instance state.SearchInstance) string {
	if instance.Phase == state.SearchNotEnabled {
		return msgWebLocalOn.T(ctx)
	}
	return msgWebLocalOff.T(ctx)
}

// turnOffLabel is the button that ends the saved provider: with the managed instance on it goes back to the automatic
// search, with it off it turns web search off.
func turnOffLabel(ctx context.Context, managed bool) string {
	if managed {
		return msgWebBackToAuto.T(ctx)
	}
	return msgWebTurnOff.T(ctx)
}

// turnOffConfirm is the question the turn-off button asks first, worded like its action.
func turnOffConfirm(ctx context.Context, managed bool) string {
	if managed {
		return msgWebConfirmBackToAuto.T(ctx)
	}
	return msgWebConfirmOff.T(ctx)
}

// webTabNotice is the confirmation the web search tab shows. With the managed instance on, turning web search off means the
// automatic search is back, and the notice says so.
func webTabNotice(ctx context.Context, notice state.Notice, managed bool) string {
	if notice == state.NoticeWebDeleted && managed {
		return msgWebAutoRestored.T(ctx)
	}
	return webNotice(ctx, notice)
}

// webNotice is the confirmation of a web search or exception action.
func webNotice(ctx context.Context, notice state.Notice) string {
	switch notice {
	case state.NoticeWebSaved:
		return msgWebSaved.T(ctx)
	case state.NoticeWebDeleted:
		return msgWebDeleted.T(ctx)
	case state.NoticeExceptionAdded:
		return msgExceptionAdded.T(ctx)
	case state.NoticeExceptionDeleted:
		return msgExceptionDeleted.T(ctx)
	case state.NoticeLocalEnabled:
		return msgWebLocalEnabled.T(ctx)
	case state.NoticeLocalDisabled:
		return msgWebLocalDisabled.T(ctx)
	default:
		return ""
	}
}

// exceptionLabel is the host and the port of an exception, with "any port" for port 0.
func exceptionLabel(ctx context.Context, ex state.ExceptionRow) string {
	if ex.Port == 0 {
		return ex.Host + " (" + msgAnyPort.T(ctx) + ")"
	}
	return ex.Host + ":" + ex.PortText
}

// providerLabel is the name of a search provider on the screen.
func providerLabel(ctx context.Context, provider string) string {
	for _, option := range webProviderOptions(ctx) {
		if option.Value == provider {
			return option.Label
		}
	}
	return provider
}

// ExceptionPortInvalid is the message of a port an exception form refuses.
func ExceptionPortInvalid(ctx context.Context) string { return msgExceptionPortInvalid.T(ctx) }

// WebSearchTabTitle is the title of the web search tab.
func WebSearchTabTitle(ctx context.Context) string { return msgTabWebSearch.T(ctx) }
