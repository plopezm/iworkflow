// Package state holds the view models and the paths of the bots screens. The handlers build them from the use cases and
// the components render them; nothing here touches storage.
package state

import "net/url"

// ProvidersHostID is the id of the element that holds the providers screen. Every action answers with the whole screen, which
// replaces the host, so the outcome of the action is shown where the user is looking. Each screen has its own host: the dock
// keeps the tabs open, and two hosts with one id would send an answer to the wrong tab.
const ProvidersHostID = "bots-providers"

// Tab paths. The dock opens them; the screens link between them.
const (
	ProvidersPath   = "/bots/providers"
	PermissionsPath = "/bots/permissions"
)

// Endpoints of the providers screen.
const (
	ProviderEditorPath = "/bots/providers/editor"
	ProviderSavePath   = "/bots/providers/save"
)

// Endpoints of the CLI session of one subscription provider. The patterns are the routes; the functions build the URLs.
const (
	ProviderSessionPathPattern       = "/bots/providers/{id}/session"
	ProviderSessionLoginPathPattern  = "/bots/providers/{id}/session/login"
	ProviderSessionCancelPathPattern = "/bots/providers/{id}/session/cancel"
	ProviderSessionCodePathPattern   = "/bots/providers/{id}/session/code"
)

// Session states of a subscription provider, named as the screens show them (the values of models.SubscriptionState).
const (
	SessionConnected    = "connected"
	SessionNotConnected = "not_connected"
	SessionSigningIn    = "signing_in"
	SessionFailed       = "failed"
	SessionNotInstalled = "not_installed"
)

// ProviderSessionPath is the session fragment of one provider. It is polled while the sign-in runs.
func ProviderSessionPath(id string) string {
	return "/bots/providers/" + url.PathEscape(id) + "/session"
}

// ProviderSessionLoginPath starts the sign-in of one provider.
func ProviderSessionLoginPath(id string) string {
	return ProviderSessionPath(id) + "/login"
}

// ProviderSessionCancelPath cancels the running sign-in of one provider.
func ProviderSessionCancelPath(id string) string {
	return ProviderSessionPath(id) + "/cancel"
}

// ProviderSessionCodePath sends the code pasted from the browser to the running sign-in of one provider.
func ProviderSessionCodePath(id string) string {
	return ProviderSessionPath(id) + "/code"
}

// ProviderDeletePath is the endpoint that deletes one provider.
func ProviderDeletePath(id string) string {
	return "/bots/providers/" + url.PathEscape(id) + "/delete"
}

// ProviderEditorURL is the editor of one provider, or of a new one when id is empty.
func ProviderEditorURL(id string) string {
	if id == "" {
		return ProviderEditorPath
	}
	return ProviderEditorPath + "?id=" + url.QueryEscape(id)
}

// Notice is the outcome of an action that the screen confirms.
type Notice string

const (
	// NoticeNone shows nothing.
	NoticeNone Notice = ""
	// NoticeProviderSaved confirms a saved provider.
	NoticeProviderSaved Notice = "provider_saved"
	// NoticeProviderDeleted confirms a deleted provider.
	NoticeProviderDeleted Notice = "provider_deleted"
)

// ProviderRow is one provider of the list. It never carries the secret: only whether one is stored.
type ProviderRow struct {
	ID         string
	Name       string
	Kind       string
	Credential string
	BaseURL    string
	HasSecret  bool
	Retired    bool
	// InUse is true while a bot uses the provider for chat or embeddings; such a provider cannot be deleted.
	InUse bool
	// Session is the CLI session of a subscription provider; nil for the other kinds.
	Session *ProviderSession
}

// ProviderSession is the CLI session of a subscription provider as its row and its session fragment show it. URL is the
// authorization link of a running sign-in and AcceptsCode says it waits for a pasted code. Failure is the reason the last
// action refused, never the CLI output.
type ProviderSession struct {
	ProviderID  string
	State       string
	URL         string
	AcceptsCode bool
	Failure     string
}

// ProviderForm is the editor of a provider. The secret is never part of it: the field is empty and the screen says
// whether one is stored.
type ProviderForm struct {
	ID         string
	Name       string
	Kind       string
	Credential string
	BaseURL    string
	HasSecret  bool
	// ClearSecret keeps the "remove the stored key" choice of a refused save, so it is not lost on the retry.
	ClearSecret bool
	// Failure is the reason the last save was refused, shown in the editor it keeps open.
	Failure string
}

// ProvidersScreen is the providers screen: the list, or the editor when it is set, with the outcome of the last action.
type ProvidersScreen struct {
	Rows    []ProviderRow
	Editor  *ProviderForm
	Notice  Notice
	Failure string
}
