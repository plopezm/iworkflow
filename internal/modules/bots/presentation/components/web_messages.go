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
	msgWebIntro             = i18n.Msg{En: "Where the bots' web_search tool searches. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", Es: "Dónde busca la herramienta web_search de los bots. La clave se guarda y no vuelve a mostrarse: deja el campo vacío para conservarla. Una clave guardada solo se envía al proveedor y a la dirección para los que se escribió.", Zh: "Where the bots' web_search tool searches. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", De: "Where the bots' web_search tool searches. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for.", Fr: "Where the bots' web_search tool searches. The key is stored and never shown again: leave the field empty to keep it. A stored key is only sent to the provider and the address it was typed for."}
	msgWebStatusOn          = i18n.Msg{En: "On", Es: "Activa", Zh: "On", De: "On", Fr: "On"}
	msgWebStatusOff         = i18n.Msg{En: "Off: the bots cannot search the web.", Es: "Desactivada: los bots no pueden buscar en la web.", Zh: "Off: the bots cannot search the web.", De: "Off: the bots cannot search the web.", Fr: "Off: the bots cannot search the web."}
	msgWebProvider          = i18n.Msg{En: "Provider", Es: "Proveedor", Zh: "Provider", De: "Provider", Fr: "Provider"}
	msgWebAddress           = i18n.Msg{En: "Address", Es: "Dirección", Zh: "Address", De: "Address", Fr: "Address"}
	msgWebAddressHint       = i18n.Msg{En: "Required for SearXNG. Optional for the hosted providers.", Es: "Obligatoria en SearXNG. Opcional en los proveedores en la nube.", Zh: "Required for SearXNG. Optional for the hosted providers.", De: "Required for SearXNG. Optional for the hosted providers.", Fr: "Required for SearXNG. Optional for the hosted providers."}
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
