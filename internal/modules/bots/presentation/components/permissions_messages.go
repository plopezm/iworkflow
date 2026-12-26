package components

import (
	"context"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Messages of the permissions screen. The other languages repeat the English text until they are translated.
var (
	// msgAnswerHeld tells that a click on an answer was held because the list had just changed (permissions_guard.js).
	msgAnswerHeld        = i18n.Msg{En: "The list has just changed: press the answer again if it is the one you chose.", Es: "La lista acaba de cambiar: vuelve a pulsar la respuesta si es la que elegiste.", Zh: "The list has just changed: press the answer again if it is the one you chose.", De: "The list has just changed: press the answer again if it is the one you chose.", Fr: "The list has just changed: press the answer again if it is the one you chose."}
	msgTabPermissions    = i18n.Msg{En: "Permissions", Es: "Permisos", Zh: "Permissions", De: "Permissions", Fr: "Permissions"}
	msgPermissionsTitle  = i18n.Msg{En: "Permission requests", Es: "Peticiones de permiso", Zh: "Permission requests", De: "Permission requests", Fr: "Permission requests"}
	msgPermissionsIntro  = i18n.Msg{En: "A bot asks here before it leaves its directory, runs a command, or runs a tool action such as a write to an integration, a task or a workspace. Allow once, allow always until you revoke it, or deny. Without an answer the request is denied.", Es: "Un bot pregunta aquí antes de salir de su directorio, ejecutar un comando o ejecutar una acción de herramienta, como escribir en una integración, una tarea o un espacio de trabajo. Permite una vez, permite siempre hasta que lo revoques, o deniega. Sin respuesta, la petición se deniega.", Zh: "A bot asks here before it leaves its directory, runs a command, or runs a tool action such as a write to an integration, a task or a workspace. Allow once, allow always until you revoke it, or deny. Without an answer the request is denied.", De: "A bot asks here before it leaves its directory, runs a command, or runs a tool action such as a write to an integration, a task or a workspace. Allow once, allow always until you revoke it, or deny. Without an answer the request is denied.", Fr: "A bot asks here before it leaves its directory, runs a command, or runs a tool action such as a write to an integration, a task or a workspace. Allow once, allow always until you revoke it, or deny. Without an answer the request is denied."}
	msgOpenRequests      = i18n.Msg{En: "Waiting for you", Es: "Esperando tu decisión", Zh: "Waiting for you", De: "Waiting for you", Fr: "Waiting for you"}
	msgDecidedRequests   = i18n.Msg{En: "Decided", Es: "Decididas", Zh: "Decided", De: "Decided", Fr: "Decided"}
	msgGrantsTitle       = i18n.Msg{En: "Active grants", Es: "Permisos activos", Zh: "Active grants", De: "Active grants", Fr: "Active grants"}
	msgNoOpenRequests    = i18n.Msg{En: "No request is waiting.", Es: "No hay peticiones pendientes.", Zh: "No request is waiting.", De: "No request is waiting.", Fr: "No request is waiting."}
	msgNoDecidedRequests = i18n.Msg{En: "No decisions yet.", Es: "Aún no hay decisiones.", Zh: "No decisions yet.", De: "No decisions yet.", Fr: "No decisions yet."}
	msgNoGrants          = i18n.Msg{En: "No grant is active.", Es: "No hay permisos activos.", Zh: "No grant is active.", De: "No grant is active.", Fr: "No grant is active."}
	msgAllowOnce         = i18n.Msg{En: "Allow once", Es: "Permitir una vez", Zh: "Allow once", De: "Allow once", Fr: "Allow once"}
	msgAllowAlways       = i18n.Msg{En: "Allow always", Es: "Permitir siempre", Zh: "Allow always", De: "Allow always", Fr: "Allow always"}
	msgAlwaysNotOffered  = i18n.Msg{En: "Allow always is not offered for this action: it starts an agent, so each start needs its own answer.", Es: "Permitir siempre no se ofrece para esta acción: inicia un agente, así que cada inicio necesita su propia respuesta.", Zh: "Allow always is not offered for this action: it starts an agent, so each start needs its own answer.", De: "Allow always is not offered for this action: it starts an agent, so each start needs its own answer.", Fr: "Allow always is not offered for this action: it starts an agent, so each start needs its own answer."}
	msgDenyRequest       = i18n.Msg{En: "Deny", Es: "Denegar", Zh: "Deny", De: "Deny", Fr: "Deny"}
	msgRevoke            = i18n.Msg{En: "Revoke", Es: "Revocar", Zh: "Revoke", De: "Revoke", Fr: "Revoke"}
	msgConfirmRevoke     = i18n.Msg{En: "Revoke this grant? The bot will ask again next time.", Es: "¿Revocar este permiso? El bot volverá a preguntar la próxima vez.", Zh: "Revoke this grant? The bot will ask again next time.", De: "Revoke this grant? The bot will ask again next time.", Fr: "Revoke this grant? The bot will ask again next time."}
	msgColAction         = i18n.Msg{En: "Action", Es: "Acción", Zh: "Action", De: "Action", Fr: "Action"}
	msgColRequested      = i18n.Msg{En: "Requested", Es: "Pedido", Zh: "Requested", De: "Requested", Fr: "Requested"}
	msgColDecidedBy      = i18n.Msg{En: "Decided by", Es: "Decidió", Zh: "Decided by", De: "Decided by", Fr: "Decided by"}
	msgGrantOnce         = i18n.Msg{En: "Once", Es: "Una vez", Zh: "Once", De: "Once", Fr: "Once"}
	msgGrantAlways       = i18n.Msg{En: "Always", Es: "Siempre", Zh: "Always", De: "Always", Fr: "Always"}
	msgDecisionAllowOnce = i18n.Msg{En: "Allowed once", Es: "Permitida una vez", Zh: "Allowed once", De: "Allowed once", Fr: "Allowed once"}
	msgDecisionAlways    = i18n.Msg{En: "Allowed always", Es: "Permitida siempre", Zh: "Allowed always", De: "Allowed always", Fr: "Allowed always"}
	msgDecisionDeny      = i18n.Msg{En: "Denied", Es: "Denegada", Zh: "Denied", De: "Denied", Fr: "Denied"}
	msgOnceScope         = i18n.Msg{En: "Allow once covers only this request, with these headers and this body:", Es: "Permitir una vez cubre solo esta petición, con estas cabeceras y este cuerpo:", Zh: "Allow once covers only this request, with these headers and this body:", De: "Allow once covers only this request, with these headers and this body:", Fr: "Allow once covers only this request, with these headers and this body:"}
	msgArguments         = i18n.Msg{En: "Complete arguments", Es: "Argumentos completos", Zh: "Complete arguments", De: "Complete arguments", Fr: "Complete arguments"}
	msgActionTool        = i18n.Msg{En: "Tool action", Es: "Acción de herramienta", Zh: "Tool action", De: "Tool action", Fr: "Tool action"}
	msgOnceToolScope     = i18n.Msg{En: "Allow once covers only this exact call, with these arguments:", Es: "Permitir una vez cubre solo esta llamada exacta, con estos argumentos:", Zh: "Allow once covers only this exact call, with these arguments:", De: "Allow once covers only this exact call, with these arguments:", Fr: "Allow once covers only this exact call, with these arguments:"}
	msgDecisionRecorded  = i18n.Msg{En: "Decision recorded.", Es: "Decisión registrada.", Zh: "Decision recorded.", De: "Decision recorded.", Fr: "Decision recorded."}
	msgGrantIgnored      = i18n.Msg{En: "Ignored: an allow-always grant does not allow this action, because it starts an agent. Each start needs its own answer. Revoke it to remove it.", Es: "Ignorado: un permiso permanente no permite esta acción, porque inicia un agente. Cada inicio necesita su propia respuesta. Revócalo para quitarlo.", Zh: "Ignored: an allow-always grant does not allow this action, because it starts an agent. Each start needs its own answer. Revoke it to remove it.", De: "Ignored: an allow-always grant does not allow this action, because it starts an agent. Each start needs its own answer. Revoke it to remove it.", Fr: "Ignored: an allow-always grant does not allow this action, because it starts an agent. Each start needs its own answer. Revoke it to remove it."}
	msgGrantRevoked      = i18n.Msg{En: "Grant revoked.", Es: "Permiso revocado.", Zh: "Grant revoked.", De: "Grant revoked.", Fr: "Grant revoked."}
)

// permissionActionText is the label of the action a request or grant is for. The tool action is labelled here; the others are shown as
// their names.
func permissionActionText(ctx context.Context, action string) string {
	if action == "tool" {
		return msgActionTool.T(ctx)
	}
	return action
}

// permissionOnceScopeText says what a one-time answer covers beyond its target: a tool call is its exact arguments, an http request is its
// headers and body.
func permissionOnceScopeText(ctx context.Context, action string) string {
	if action == "tool" {
		return msgOnceToolScope.T(ctx)
	}
	return msgOnceScope.T(ctx)
}

// decisionText is the label of a decision of the screen.
func decisionText(ctx context.Context, decision string) string {
	switch decision {
	case "allow_once":
		return msgDecisionAllowOnce.T(ctx)
	case "allow_always":
		return msgDecisionAlways.T(ctx)
	default:
		return msgDecisionDeny.T(ctx)
	}
}

// grantKindText is whether a grant is for one use or until revoked.
func grantKindText(ctx context.Context, once bool) string {
	if once {
		return msgGrantOnce.T(ctx)
	}
	return msgGrantAlways.T(ctx)
}

// permissionNotice is the confirmation of a permissions action.
func permissionNotice(ctx context.Context, notice state.Notice) string {
	switch notice {
	case state.NoticePermissionDecided:
		return msgDecisionRecorded.T(ctx)
	case state.NoticePermissionRevoked:
		return msgGrantRevoked.T(ctx)
	default:
		return ""
	}
}

// PermissionsTabTitle is the title of the permissions tab.
func PermissionsTabTitle(ctx context.Context) string { return msgTabPermissions.T(ctx) }
