package components

import (
	"context"
	"net/url"
	"strings"

	"iworkflow/internal/core/i18n"
)

// Routes of the CLI sign-in of a runtime with a subscription, shown in the agent card. The pattern is the route; the functions
// build the addresses of one runtime.
const SubscriptionSessionPathPattern = "/agent-settings/session/{runtime}"

// SubscriptionSessionPath is the session fragment of one runtime. It is polled while its sign-in runs.
func SubscriptionSessionPath(runtime string) string {
	return "/agent-settings/session/" + url.PathEscape(runtime)
}

// SubscriptionLoginPath starts the sign-in of one runtime.
func SubscriptionLoginPath(runtime string) string { return SubscriptionSessionPath(runtime) + "/login" }

// SubscriptionCancelPath cancels the running sign-in of one runtime.
func SubscriptionCancelPath(runtime string) string {
	return SubscriptionSessionPath(runtime) + "/cancel"
}

// SubscriptionCodePath sends the code pasted from the browser to the running sign-in of one runtime.
func SubscriptionCodePath(runtime string) string { return SubscriptionSessionPath(runtime) + "/code" }

// The states of a sign-in as the fragment names them: the values of the domain's subscription states.
const (
	subscriptionConnected    = "connected"
	subscriptionNotConnected = "not_connected"
	subscriptionSigningIn    = "signing_in"
	subscriptionFailed       = "failed"
	subscriptionNotInstalled = "not_installed"
)

// SubscriptionView is what the session fragment of a runtime shows. URL is set while the sign-in waits for the user.
// Failure is the fixed message of an action that failed; StatusError is the fixed message of a status that cannot be read.
// Neither is the raw text of a CLI.
type SubscriptionView struct {
	Runtime     string
	State       string
	URL         string
	AcceptsCode bool
	Failure     string
	StatusError string
}

// subscriptionPollTrigger polls the session every 2 s, but only while a sign-in runs and no request of the fragment is in
// flight: the filter is iwfSessionPollAllowed (web/static/js/bots_provider_login.js, loaded on every page).
const subscriptionPollTrigger = "every 2s [iwfSessionPollAllowed(this)]"

// subscriptionRefreshEvent asks a slot for its state again. The morph hook sends it when it keeps a filled slot through a card
// re-render (web/static/js/agent_session_slot.js, SESSION_REFRESH_EVENT); the two names must match.
const subscriptionRefreshEvent = "iwf-session-refresh"

// subscriptionSessionID is the id of the session fragment of one runtime; the actions replace it by this id.
func subscriptionSessionID(runtime string) string {
	return "agent-session-" + strings.ReplaceAll(runtime, "/", "-")
}

// subscriptionSessionTarget is the selector the actions of a session replace.
func subscriptionSessionTarget(runtime string) string {
	return "#" + subscriptionSessionID(runtime)
}

// subscriptionStateText is the label of a sign-in state.
func subscriptionStateText(ctx context.Context, state string) string {
	switch state {
	case subscriptionConnected:
		return msgSubscriptionConnected.T(ctx)
	case subscriptionSigningIn:
		return msgSubscriptionSigningIn.T(ctx)
	case subscriptionFailed:
		return msgSubscriptionFailed.T(ctx)
	case subscriptionNotInstalled:
		return msgSubscriptionNotInstalled.T(ctx)
	default:
		return msgSubscriptionNotConnected.T(ctx)
	}
}

// subscriptionSignInText is the label of the button that starts a sign-in: again after a failure.
func subscriptionSignInText(ctx context.Context, state string) string {
	if state == subscriptionFailed {
		return msgSubscriptionSignInAgain.T(ctx)
	}
	return msgSubscriptionSignIn.T(ctx)
}

var (
	msgSubscriptionConnected = i18n.Msg{
		En: "Connected", Es: "Conectada", Zh: "已连接", De: "Verbunden", Fr: "Connectée",
	}
	msgSubscriptionNotConnected = i18n.Msg{
		En: "Not connected", Es: "No conectada", Zh: "未连接", De: "Nicht verbunden", Fr: "Non connectée",
	}
	msgSubscriptionSigningIn = i18n.Msg{
		En: "Signing in", Es: "Iniciando sesión", Zh: "正在登录", De: "Anmeldung läuft", Fr: "Connexion en cours",
	}
	msgSubscriptionFailed = i18n.Msg{
		En: "Failed", Es: "Error", Zh: "失败", De: "Fehlgeschlagen", Fr: "Échec",
	}
	msgSubscriptionNotInstalled = i18n.Msg{
		En: "CLI not installed", Es: "CLI no instalada", Zh: "未安装 CLI", De: "CLI nicht installiert", Fr: "CLI non installée",
	}
	msgSubscriptionSignIn = i18n.Msg{
		En: "Sign in", Es: "Iniciar sesión", Zh: "登录", De: "Anmelden", Fr: "Se connecter",
	}
	msgSubscriptionSignInAgain = i18n.Msg{
		En: "Sign in again", Es: "Volver a iniciar sesión", Zh: "重新登录", De: "Erneut anmelden", Fr: "Se reconnecter",
	}
	msgSubscriptionCancel = i18n.Msg{
		En: "Cancel sign-in", Es: "Cancelar el inicio de sesión", Zh: "取消登录", De: "Anmeldung abbrechen", Fr: "Annuler la connexion",
	}
	msgSubscriptionLink = i18n.Msg{
		En: "Open the sign-in link", Es: "Abrir el enlace de inicio de sesión", Zh: "打开登录链接", De: "Anmeldelink öffnen", Fr: "Ouvrir le lien de connexion",
	}
	msgSubscriptionHint = i18n.Msg{
		En: "The browser opens on this machine. Finish the sign-in there.",
		Es: "El navegador se abre en este equipo. Termina el inicio de sesión allí.",
		Zh: "浏览器在本机打开。请在那里完成登录。",
		De: "Der Browser öffnet sich auf diesem Rechner. Schließe die Anmeldung dort ab.",
		Fr: "Le navigateur s’ouvre sur cette machine. Terminez la connexion là-bas.",
	}
	msgSubscriptionCodeField = i18n.Msg{
		En: "Code", Es: "Código", Zh: "代码", De: "Code", Fr: "Code",
	}
	msgSubscriptionSendCode = i18n.Msg{
		En: "Send code", Es: "Enviar código", Zh: "发送代码", De: "Code senden", Fr: "Envoyer le code",
	}
	msgSubscriptionActionFailed = i18n.Msg{
		En: "The action failed:", Es: "No se pudo completar la acción:", Zh: "操作失败：", De: "Die Aktion ist fehlgeschlagen:", Fr: "L’action a échoué :",
	}
)
