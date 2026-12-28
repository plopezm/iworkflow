package components

import (
	"net/url"

	"github.com/a-h/templ"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/cloud_accounts/presentation/state"
)

// The ids the screen targets. The morph swaps replace these nodes, so each one is stable.
const (
	// SectionID is the whole section: the form and the accounts.
	SectionID = "cloud-accounts"
	// FieldsID is the part of the form that depends on the kind and the sign-in.
	FieldsID = "cloud-accounts-fields"
	// includeFields are the inputs the kind and sign-in selects send along, so the form keeps what the user typed. The secrets
	// are never listed: they are never part of a GET.
	includeFields = "[name=kind],[name=auth],[name=alias],[name=client_id],[name=tenant],[name=authority_url],[name=resource_uri],[name=redirect_port],[name=ews_url],[name=user_name]"
	// routeBase is the path of every route of the screen.
	routeBase = "/cloud-accounts"
)

// CardID is the id of the card of one account.
func CardID(accountID string) string { return "cloud-account-" + accountID }

// FieldsURL is the route that renders the form fields of a kind and sign-in.
func FieldsURL() string { return routeBase + "/fields" }

// CreateURL is the route that adds an account.
func CreateURL() string { return routeBase + "/accounts" }

// CardURL is the route that renders the card of an account.
func CardURL(accountID string) string { return routeBase + "/accounts/" + url.PathEscape(accountID) }

// ConnectURL is the route that starts the browser sign-in of an account.
func ConnectURL(accountID string) string { return CardURL(accountID) + "/connect" }

// PasswordURL is the route that stores the password of an Exchange password account.
func PasswordURL(accountID string) string { return CardURL(accountID) + "/password" }

// ClientSecretURL is the route that stores or replaces the client secret of an OAuth account.
func ClientSecretURL(accountID string) string { return CardURL(accountID) + "/client-secret" }

// BotsURL is the route that assigns the bots of an account.
func BotsURL(accountID string) string { return CardURL(accountID) + "/bots" }

// DisconnectURL is the route that removes an account and its secrets.
func DisconnectURL(accountID string) string { return CardURL(accountID) + "/disconnect" }

// PollURL is the route a pending card refreshes from. The poll keeps the confirmation of a disconnect and the notice the card
// shows, so a refresh never morphs them away.
func PollURL(card state.Card) string {
	query := url.Values{}
	if card.Confirm {
		query.Set("confirm", "disconnect")
	}
	if card.Notice != "" {
		query.Set("notice", string(card.Notice))
	}
	poll := CardURL(card.ID)
	if len(query) > 0 {
		poll += "?" + query.Encode()
	}
	return poll
}

// cardAttrs are the attributes of a card: while a sign-in is pending the card refreshes itself by morph until it ends, and the
// card of a connect answer carries the URL the browser opens once.
func cardAttrs(card state.Card) templ.Attributes {
	attrs := templ.Attributes{"data-cloud-account": card.ID}
	if card.Pending {
		attrs["hx-get"] = PollURL(card)
		attrs["hx-trigger"] = "every 2s"
		attrs["hx-swap"] = "morph:outerHTML"
		attrs["hx-sync"] = "this:replace"
	}
	if card.OpenURL != "" {
		attrs["data-cloud-open-url"] = card.OpenURL
	}
	return attrs
}

// confirmDisconnectAttrs are the attributes of the confirm button: it removes the account and redraws the section.
func confirmDisconnectAttrs(card state.Card) templ.Attributes {
	return templ.Attributes{
		"hx-post":   DisconnectURL(card.ID),
		"hx-target": "#" + SectionID,
		"hx-swap":   "morph:outerHTML",
	}
}

// cancelDisconnectAttrs are the attributes of the cancel button: it redraws the card without the confirmation.
func cancelDisconnectAttrs(card state.Card) templ.Attributes {
	return templ.Attributes{
		"hx-get":    CardURL(card.ID),
		"hx-target": "#" + CardID(card.ID),
		"hx-swap":   "morph:outerHTML",
	}
}

// kindLabel is the name of a provider kind.
func kindLabel(kind string) i18n.Msg {
	switch kind {
	case "microsoft":
		return msgKindMicrosoft
	case "exchange":
		return msgKindExchange
	default:
		return msgKindGoogle
	}
}

// authLabel is the name of a sign-in mode.
func authLabel(auth string) i18n.Msg {
	switch auth {
	case "adfs":
		return msgAuthADFS
	case "password":
		return msgAuthPassword
	default:
		return msgAuthOAuth
	}
}

// connectLabel is the label of the sign-in button: connect a new account, reconnect one that was connected.
func connectLabel(connected bool) i18n.Msg {
	if connected {
		return msgReconnect
	}
	return msgConnect
}

// helpText is the setup help of a kind and sign-in.
func helpText(help state.HelpKey) i18n.Msg {
	switch help {
	case state.HelpMicrosoft:
		return msgHelpMicrosoft
	case state.HelpADFS:
		return msgHelpADFS
	case state.HelpPassword:
		return msgHelpPassword
	default:
		return msgHelpGoogle
	}
}

// noticeText is the text of a notice of the screen.
func noticeText(notice state.Notice) i18n.Msg {
	switch notice {
	case state.NoticeAccountAdded:
		return msgNoticeAdded
	case state.NoticePasswordSaved:
		return msgNoticePassword
	case state.NoticeSecretSaved:
		return msgNoticeSecret
	case state.NoticeBotsSaved:
		return msgNoticeBots
	case state.NoticeSignInStarted:
		return msgNoticeSignIn
	case state.NoticeDisconnected:
		return msgNoticeDisconnected
	default:
		return i18n.Msg{}
	}
}
