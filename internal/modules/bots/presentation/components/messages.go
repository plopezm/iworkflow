package components

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// The bots screens are written in English and Spanish. The other languages of the app repeat the English text for now:
// an empty string would blank the screen, so the gap is visible instead (see the T7 risk notes).

var (
	msgTabProviders          = i18n.Msg{En: "Providers", Es: "Proveedores", Zh: "Providers", De: "Providers", Fr: "Providers"}
	msgProvidersTitle        = i18n.Msg{En: "Model providers", Es: "Proveedores de modelos", Zh: "Model providers", De: "Model providers", Fr: "Model providers"}
	msgProvidersIntro        = i18n.Msg{En: "Where the bots get their models. A key is stored and never shown again: leave the field empty to keep it.", Es: "De aquí salen los modelos de los bots. La clave se guarda y no vuelve a mostrarse: deja el campo vacío para conservarla.", Zh: "Where the bots get their models. A key is stored and never shown again: leave the field empty to keep it.", De: "Where the bots get their models. A key is stored and never shown again: leave the field empty to keep it.", Fr: "Where the bots get their models. A key is stored and never shown again: leave the field empty to keep it."}
	msgNewProvider           = i18n.Msg{En: "New provider", Es: "Nuevo proveedor", Zh: "New provider", De: "New provider", Fr: "New provider"}
	msgEditProvider          = i18n.Msg{En: "Edit provider", Es: "Editar proveedor", Zh: "Edit provider", De: "Edit provider", Fr: "Edit provider"}
	msgNoProviders           = i18n.Msg{En: "No providers yet.", Es: "Aún no hay proveedores.", Zh: "No providers yet.", De: "No providers yet.", Fr: "No providers yet."}
	msgProviderName          = i18n.Msg{En: "Name", Es: "Nombre", Zh: "Name", De: "Name", Fr: "Name"}
	msgProviderKind          = i18n.Msg{En: "Protocol", Es: "Protocolo", Zh: "Protocol", De: "Protocol", Fr: "Protocol"}
	msgKindOpenAI            = i18n.Msg{En: "OpenAI-compatible (OpenAI, Ollama, LM Studio)", Es: "Compatible con OpenAI (OpenAI, Ollama, LM Studio)", Zh: "OpenAI-compatible (OpenAI, Ollama, LM Studio)", De: "OpenAI-compatible (OpenAI, Ollama, LM Studio)", Fr: "OpenAI-compatible (OpenAI, Ollama, LM Studio)"}
	msgKindAnthropic         = i18n.Msg{En: "Anthropic API", Es: "API de Anthropic", Zh: "Anthropic API", De: "Anthropic API", Fr: "Anthropic API"}
	msgKindClaudeCode        = i18n.Msg{En: "Claude Code on this machine (your own login)", Es: "Claude Code en este equipo (tu propio inicio de sesión)", Zh: "Claude Code on this machine (your own login)", De: "Claude Code on this machine (your own login)", Fr: "Claude Code on this machine (your own login)"}
	msgProviderCredential    = i18n.Msg{En: "Credential", Es: "Credencial", Zh: "Credential", De: "Credential", Fr: "Credential"}
	msgCredAPIKey            = i18n.Msg{En: "API key", Es: "Clave de API", Zh: "API key", De: "API key", Fr: "API key"}
	msgCredToken             = i18n.Msg{En: "Subscription token", Es: "Token de suscripción", Zh: "Subscription token", De: "Subscription token", Fr: "Subscription token"}
	msgProviderBaseURL       = i18n.Msg{En: "Base URL", Es: "URL base", Zh: "Base URL", De: "Base URL", Fr: "Base URL"}
	msgProviderSecret        = i18n.Msg{En: "Key or token", Es: "Clave o token", Zh: "Key or token", De: "Key or token", Fr: "Key or token"}
	msgSecretStored          = i18n.Msg{En: "A key is stored. Leave the field empty to keep it.", Es: "Hay una clave guardada. Deja el campo vacío para conservarla.", Zh: "A key is stored. Leave the field empty to keep it.", De: "A key is stored. Leave the field empty to keep it.", Fr: "A key is stored. Leave the field empty to keep it."}
	msgSecretNone            = i18n.Msg{En: "No key is stored.", Es: "No hay ninguna clave guardada.", Zh: "No key is stored.", De: "No key is stored.", Fr: "No key is stored."}
	msgClearSecret           = i18n.Msg{En: "Remove the stored key", Es: "Quitar la clave guardada", Zh: "Remove the stored key", De: "Remove the stored key", Fr: "Remove the stored key"}
	msgSave                  = i18n.Msg{En: "Save", Es: "Guardar", Zh: "Save", De: "Save", Fr: "Save"}
	msgCancel                = i18n.Msg{En: "Cancel", Es: "Cancelar", Zh: "Cancel", De: "Cancel", Fr: "Cancel"}
	msgEdit                  = i18n.Msg{En: "Edit", Es: "Editar", Zh: "Edit", De: "Edit", Fr: "Edit"}
	msgDelete                = i18n.Msg{En: "Delete", Es: "Eliminar", Zh: "Delete", De: "Delete", Fr: "Delete"}
	msgConfirmDeleteProvider = i18n.Msg{En: "Delete this provider?", Es: "¿Eliminar este proveedor?", Zh: "Delete this provider?", De: "Delete this provider?", Fr: "Delete this provider?"}
	msgProviderInUse         = i18n.Msg{En: "In use by a bot", Es: "En uso por un bot", Zh: "In use by a bot", De: "In use by a bot", Fr: "In use by a bot"}
	msgKeySet                = i18n.Msg{En: "Key stored", Es: "Clave guardada", Zh: "Key stored", De: "Key stored", Fr: "Key stored"}
	msgNoKey                 = i18n.Msg{En: "No key", Es: "Sin clave", Zh: "No key", De: "No key", Fr: "No key"}
	msgRetired               = i18n.Msg{En: "Retired: Anthropic subscription tokens are no longer sent", Es: "Retirado: los tokens de suscripción de Anthropic ya no se envían", Zh: "Retired: Anthropic subscription tokens are no longer sent", De: "Retired: Anthropic subscription tokens are no longer sent", Fr: "Retired: Anthropic subscription tokens are no longer sent"}
	msgProviderSaved         = i18n.Msg{En: "Provider saved.", Es: "Proveedor guardado.", Zh: "Provider saved.", De: "Provider saved.", Fr: "Provider saved."}
	msgProviderDeleted       = i18n.Msg{En: "Provider deleted.", Es: "Proveedor eliminado.", Zh: "Provider deleted.", De: "Provider deleted.", Fr: "Provider deleted."}
	msgActionFailed          = i18n.Msg{En: "The action failed:", Es: "La acción falló:", Zh: "The action failed:", De: "The action failed:", Fr: "The action failed:"}
)

// kindText is the label of a provider protocol.
func kindText(ctx context.Context, kind string) string {
	switch kind {
	case "anthropic":
		return msgKindAnthropic.T(ctx)
	case "claude-code":
		return msgKindClaudeCode.T(ctx)
	default:
		return msgKindOpenAI.T(ctx)
	}
}
