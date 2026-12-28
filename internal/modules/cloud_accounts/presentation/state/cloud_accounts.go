// Package state holds the view models of the cloud accounts Settings screen. They carry keys and values, never text in a
// language: the components translate the keys, so each language renders the same state. They never carry a secret: a
// client secret or a password is not part of any model.
package state

import (
	"strconv"

	cloudmodels "iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// Notice is what the screen says after an action.
type Notice string

// The notices of the screen.
const (
	NoticeAccountAdded  Notice = "account_added"
	NoticePasswordSaved Notice = "password_saved"
	NoticeSecretSaved   Notice = "secret_saved"
	NoticeBotsSaved     Notice = "bots_saved"
	NoticeSignInStarted Notice = "sign_in_started"
	NoticeDisconnected  Notice = "disconnected"
)

// NoticeOf returns the notice a value names, or false for an unknown value or none. The screen reads a notice from a URL this
// way, so only the notices of the screen are ever rendered.
func NoticeOf(value string) (Notice, bool) {
	for _, notice := range []Notice{
		NoticeAccountAdded, NoticePasswordSaved, NoticeSecretSaved, NoticeBotsSaved, NoticeSignInStarted, NoticeDisconnected,
	} {
		if string(notice) == value {
			return notice, true
		}
	}
	return "", false
}

// HelpKey names the setup help of a kind and sign-in.
type HelpKey string

// The setup helps.
const (
	HelpGoogle    HelpKey = "google"
	HelpMicrosoft HelpKey = "microsoft"
	HelpADFS      HelpKey = "adfs"
	HelpPassword  HelpKey = "password"
)

// Option is one choice of a select.
type Option struct {
	Value    string
	Selected bool
}

// Entered is what the user typed, except the secrets: a client secret or a password is never sent back to the page.
type Entered struct {
	Alias        string
	ClientID     string
	Tenant       string
	AuthorityURL string
	ResourceURI  string
	RedirectPort string
	EWSURL       string
	UserName     string
}

// Fields is the form that adds an account for one kind and sign-in. Only the fields the kind needs are shown.
type Fields struct {
	Kind              string
	Auth              string
	Kinds             []Option
	Auths             []Option
	Entered           Entered
	NeedsClientID     bool
	NeedsClientSecret bool
	NeedsTenant       bool
	NeedsADFS         bool
	NeedsEWS          bool
	NeedsUserName     bool
	NeedsPassword     bool
	Help              HelpKey
	RedirectURI       string
}

// Section is the whole Settings section: the form and the accounts.
type Section struct {
	Notice   Notice
	Error    string
	Form     Fields
	Accounts []Card
	NoBots   bool
}

// BotChoice is one bot a card can assign the account to.
type BotChoice struct {
	ID       string
	Name     string
	Assigned bool
}

// Card is one account: its state, its last error and the controls that act on it.
type Card struct {
	ID          string
	Alias       string
	Kind        string
	Auth        string
	Connected   bool
	LastError   string
	Pending     bool
	SignInURL   string
	OpenURL     string
	RedirectURI string
	Bots        []BotChoice
	Confirm     bool
	Error       string
	Notice      Notice
	NoBots      bool
	CanConnect  bool
	CanPassword bool

	CanClientSecret bool
}

// KindsOf lists the provider kinds in the order the form shows them.
func KindsOf() []string {
	return []string{string(cloudmodels.KindGoogle), string(cloudmodels.KindMicrosoft), string(cloudmodels.KindExchange)}
}

// AuthsOf lists the sign-in modes a kind offers; the first one is the default.
func AuthsOf(kind string) []string {
	switch cloudmodels.Kind(kind) {
	case cloudmodels.KindGoogle, cloudmodels.KindMicrosoft:
		return []string{string(cloudmodels.AuthOAuth)}
	case cloudmodels.KindExchange:
		return []string{string(cloudmodels.AuthADFS), string(cloudmodels.AuthPassword)}
	default:
		return nil
	}
}

// NormalizeKindAuth returns a kind and a sign-in the form can show: an unknown kind is Google, and a sign-in the kind does not
// offer is its default.
func NormalizeKindAuth(kind string, auth string) (string, string) {
	if !contains(KindsOf(), kind) {
		kind = string(cloudmodels.KindGoogle)
	}
	allowed := AuthsOf(kind)
	if !contains(allowed, auth) {
		auth = allowed[0]
	}
	return kind, auth
}

// FieldsFor builds the form of a kind and sign-in, keeping what the user typed.
func FieldsFor(kind string, auth string, entered Entered) Fields {
	kind, auth = NormalizeKindAuth(kind, auth)
	fields := Fields{Kind: kind, Auth: auth, Entered: entered, Help: helpOf(kind, auth)}
	for _, option := range KindsOf() {
		fields.Kinds = append(fields.Kinds, Option{Value: option, Selected: option == kind})
	}
	for _, option := range AuthsOf(kind) {
		fields.Auths = append(fields.Auths, Option{Value: option, Selected: option == auth})
	}
	switch {
	case cloudmodels.Kind(kind) == cloudmodels.KindExchange && cloudmodels.Auth(auth) == cloudmodels.AuthADFS:
		// AD FS asks for the authority, the client id, the resource, the redirect port and the EWS URL; no client secret (S4).
		fields.NeedsClientID = true
		fields.NeedsADFS = true
		fields.NeedsEWS = true
	case cloudmodels.Kind(kind) == cloudmodels.KindExchange:
		fields.NeedsEWS = true
		fields.NeedsUserName = true
		fields.NeedsPassword = true
	case cloudmodels.Kind(kind) == cloudmodels.KindMicrosoft:
		fields.NeedsClientID = true
		fields.NeedsClientSecret = true
		fields.NeedsTenant = true
	default:
		fields.NeedsClientID = true
		fields.NeedsClientSecret = true
	}
	fields.RedirectURI = RedirectURIOf(kind, auth, entered.RedirectPort)
	return fields
}

// RedirectURIOf is the redirect URI the provider app must register for a kind and sign-in. It is the URI the OAuth client
// sends (oauth/client.go): the loopback host and the /callback path, with the port the listener picks (Google, Microsoft; the
// provider matches any port) or the port the user enters (AD FS). An AD FS port that is not entered yet shows as a placeholder.
// A password account has no redirect.
func RedirectURIOf(kind string, auth string, port string) string {
	switch {
	case cloudmodels.Kind(kind) == cloudmodels.KindGoogle:
		return "http://127.0.0.1/callback"
	case cloudmodels.Kind(kind) == cloudmodels.KindMicrosoft:
		return "http://localhost/callback"
	case cloudmodels.Kind(kind) == cloudmodels.KindExchange && cloudmodels.Auth(auth) == cloudmodels.AuthADFS:
		if port == "" {
			port = "<port>"
		}
		return "http://localhost:" + port + "/callback"
	default:
		return ""
	}
}

// CardOf builds the card of an account. The bots are the catalog, each marked when the account is assigned to it; the
// handler sets the notices, the errors and the sign-in state.
func CardOf(account cloudmodels.Account, bots []outbound.BotRef) Card {
	card := Card{
		ID:          account.ID(),
		Alias:       account.Alias(),
		Kind:        string(account.Kind()),
		Auth:        string(account.Auth()),
		Connected:   account.Connected(),
		LastError:   account.LastError(),
		RedirectURI: RedirectURIOf(string(account.Kind()), string(account.Auth()), portOf(account)),
		NoBots:      len(bots) == 0,
		CanConnect:  account.Auth() != cloudmodels.AuthPassword,
		CanPassword: account.Auth() == cloudmodels.AuthPassword,
	}
	card.CanClientSecret = account.Auth() == cloudmodels.AuthOAuth
	assigned := map[string]bool{}
	for _, id := range account.BotIDs() {
		assigned[id] = true
	}
	for _, bot := range bots {
		card.Bots = append(card.Bots, BotChoice{ID: bot.ID, Name: bot.Name, Assigned: assigned[bot.ID]})
	}
	return card
}

// portOf is the redirect port of an AD FS account as text, or empty.
func portOf(account cloudmodels.Account) string {
	if account.Auth() != cloudmodels.AuthADFS {
		return ""
	}
	port := account.Settings().RedirectPort
	if port == 0 {
		return ""
	}
	return strconv.Itoa(port)
}

func helpOf(kind string, auth string) HelpKey {
	switch {
	case cloudmodels.Kind(kind) == cloudmodels.KindGoogle:
		return HelpGoogle
	case cloudmodels.Kind(kind) == cloudmodels.KindMicrosoft:
		return HelpMicrosoft
	case cloudmodels.Auth(auth) == cloudmodels.AuthPassword:
		return HelpPassword
	default:
		return HelpADFS
	}
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
