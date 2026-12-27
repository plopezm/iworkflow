package models

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

// Kind is the provider family of an account.
type Kind string

const (
	// KindGoogle is Gmail and Drive.
	KindGoogle Kind = "google"
	// KindMicrosoft is Outlook and OneDrive, personal or work.
	KindMicrosoft Kind = "microsoft"
	// KindExchange is an on-premises Exchange server (mail only).
	KindExchange Kind = "exchange"
)

// Auth is how the account signs in.
type Auth string

const (
	// AuthOAuth is the browser sign-in with PKCE (Google and Microsoft).
	AuthOAuth Auth = "oauth"
	// AuthADFS is the browser sign-in through AD FS (Exchange on-premises).
	AuthADFS Auth = "adfs"
	// AuthPassword is a user name and password entered in Settings (Exchange on-premises).
	AuthPassword Auth = "password"
)

// DefaultTenant is the Microsoft tenant used when none is set.
const DefaultTenant = "common"

const (
	maxIDLength       int = 64
	maxClientIDLength int = 256
	maxUserNameLength int = 256
	maxURILength      int = 512
)

var (
	aliasPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	tenantPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$`)
)

// reservedAliases are the ids the bots' own integrations already use. An account takes its alias as its integration id,
// so it may not take one of these, nor the prefix of the MCP servers.
var reservedAliases = map[string]bool{"github": true, "gitlab": true, "jira": true}

// reservedAliasPrefix is the namespace of the MCP server ids.
const reservedAliasPrefix = "mcp_"

// Settings is the non-secret configuration of an account. Only the fields of its kind and auth are kept.
type Settings struct {
	// ClientID is the OAuth application id (Google, Microsoft, AD FS).
	ClientID string
	// Tenant is the Microsoft tenant; NewAccount sets DefaultTenant when empty.
	Tenant string
	// AuthorityURL is the AD FS base URL (https).
	AuthorityURL string
	// ResourceURI is the AD FS resource the tokens are issued for.
	ResourceURI string
	// RedirectPort is the loopback port of the AD FS redirect URI (1..65535).
	RedirectPort int
	// EWSURL is the Exchange Web Services endpoint (https).
	EWSURL string
	// UserName is the account name of a password account.
	UserName string
}

// Account is one mailbox and drive a bot may use. Build it with NewAccount; its fields cannot break its invariants.
type Account struct {
	id        string
	alias     string
	kind      Kind
	auth      Auth
	settings  Settings
	connected bool
	lastError string
	botIDs    []string
}

// NewAccount validates the identity and the settings for the kind and auth, and returns an account with no bots,
// not connected.
func NewAccount(id string, alias string, kind Kind, auth Auth, settings Settings) (Account, error) {
	if err := requireID(id); err != nil {
		return Account{}, err
	}
	if !aliasPattern.MatchString(alias) {
		return Account{}, fmt.Errorf("%w: the alias must match %s", cerrors.ErrInvalidAccount, aliasPattern.String())
	}
	if reservedAliases[alias] || strings.HasPrefix(alias, reservedAliasPrefix) {
		return Account{}, fmt.Errorf("%w: the alias %q is the id of a built-in integration", cerrors.ErrInvalidAccount, alias)
	}
	normalized, err := normalizeSettings(kind, auth, settings)
	if err != nil {
		return Account{}, err
	}
	return Account{id: id, alias: alias, kind: kind, auth: auth, settings: normalized, botIDs: []string{}}, nil
}

// ID is the internal identifier.
func (a Account) ID() string { return a.id }

// Alias is the unique name the user gives the account.
func (a Account) Alias() string { return a.alias }

// Kind is the provider family.
func (a Account) Kind() Kind { return a.kind }

// Auth is the sign-in mode.
func (a Account) Auth() Auth { return a.auth }

// Settings is the non-secret configuration.
func (a Account) Settings() Settings { return a.settings }

// Connected says whether the vault holds a usable credential.
func (a Account) Connected() bool { return a.connected }

// LastError is the safe message of the last failed connection, or empty.
func (a Account) LastError() string { return a.lastError }

// BotIDs returns the bots that may use the account.
func (a Account) BotIDs() []string { return append([]string(nil), a.botIDs...) }

// WithConnection returns a copy with the connection state. lastError must be a fixed, safe message.
func (a Account) WithConnection(connected bool, lastError string) Account {
	a.connected = connected
	a.lastError = lastError
	return a
}

// WithBots returns a copy assigned to the given bots. Duplicates are removed and blank ids are refused.
func (a Account) WithBots(botIDs []string) (Account, error) {
	seen := make(map[string]bool, len(botIDs))
	assigned := make([]string, 0, len(botIDs))
	for _, raw := range botIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return Account{}, fmt.Errorf("%w: a bot id is empty", cerrors.ErrInvalidAccount)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		assigned = append(assigned, id)
	}
	sort.Strings(assigned)
	a.botIDs = assigned
	return a, nil
}

// ExpectedHosts are the only hosts a bearer token of the account may be sent to, as host or host:port. A host without
// a port means the https default port.
func ExpectedHosts(account Account) ([]string, error) {
	switch account.kind {
	case KindGoogle:
		return []string{"gmail.googleapis.com", "www.googleapis.com"}, nil
	case KindMicrosoft:
		return []string{"graph.microsoft.com"}, nil
	case KindExchange:
		parsed, err := url.Parse(account.settings.EWSURL)
		if err != nil || parsed.Hostname() == "" {
			return nil, fmt.Errorf("%w: the EWS URL has no host", cerrors.ErrInvalidAccount)
		}
		return []string{strings.ToLower(parsed.Host)}, nil
	default:
		return nil, fmt.Errorf("%w: unknown kind %q", cerrors.ErrInvalidAccount, account.kind)
	}
}

func normalizeSettings(kind Kind, auth Auth, s Settings) (Settings, error) {
	switch {
	case kind == KindGoogle && auth == AuthOAuth:
		clientID, err := requireClientID(s.ClientID)
		if err != nil {
			return Settings{}, err
		}
		return Settings{ClientID: clientID}, nil
	case kind == KindMicrosoft && auth == AuthOAuth:
		clientID, err := requireClientID(s.ClientID)
		if err != nil {
			return Settings{}, err
		}
		tenant := strings.TrimSpace(s.Tenant)
		if tenant == "" {
			tenant = DefaultTenant
		}
		if !tenantPattern.MatchString(tenant) {
			return Settings{}, fmt.Errorf("%w: the tenant is not a valid name or id", cerrors.ErrInvalidAccount)
		}
		return Settings{ClientID: clientID, Tenant: tenant}, nil
	case kind == KindExchange && auth == AuthADFS:
		clientID, err := requireClientID(s.ClientID)
		if err != nil {
			return Settings{}, err
		}
		authority, err := requireHTTPS("the AD FS authority URL", s.AuthorityURL)
		if err != nil {
			return Settings{}, err
		}
		ews, err := requireHTTPS("the EWS URL", s.EWSURL)
		if err != nil {
			return Settings{}, err
		}
		resource := strings.TrimSpace(s.ResourceURI)
		if resource == "" || len(resource) > maxURILength || strings.ContainsAny(resource, " \t\r\n") {
			return Settings{}, fmt.Errorf("%w: the resource URI is required", cerrors.ErrInvalidAccount)
		}
		if s.RedirectPort < 1 || s.RedirectPort > 65535 {
			return Settings{}, fmt.Errorf("%w: the redirect port must be 1..65535", cerrors.ErrInvalidAccount)
		}
		return Settings{
			ClientID: clientID, AuthorityURL: authority, ResourceURI: resource,
			RedirectPort: s.RedirectPort, EWSURL: ews,
		}, nil
	case kind == KindExchange && auth == AuthPassword:
		ews, err := requireHTTPS("the EWS URL", s.EWSURL)
		if err != nil {
			return Settings{}, err
		}
		userName := strings.TrimSpace(s.UserName)
		if userName == "" || len(userName) > maxUserNameLength || strings.ContainsAny(userName, "\r\n\x00") {
			return Settings{}, fmt.Errorf("%w: the user name is required and must be one line", cerrors.ErrInvalidAccount)
		}
		return Settings{EWSURL: ews, UserName: userName}, nil
	default:
		return Settings{}, fmt.Errorf("%w: %q cannot sign in with %q", cerrors.ErrInvalidAccount, kind, auth)
	}
}

func requireID(id string) error {
	if strings.TrimSpace(id) == "" || len(id) > maxIDLength {
		return fmt.Errorf("%w: the account id is required", cerrors.ErrInvalidAccount)
	}
	return nil
}

func requireClientID(raw string) (string, error) {
	clientID := strings.TrimSpace(raw)
	if clientID == "" || len(clientID) > maxClientIDLength || strings.ContainsAny(clientID, " \t\r\n\x00") {
		return "", fmt.Errorf("%w: the client id is required and must have no spaces", cerrors.ErrInvalidAccount)
	}
	return clientID, nil
}

// requireHTTPS accepts an absolute https URL without user information or fragment and returns it without a trailing
// slash.
func requireHTTPS(label string, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || len(trimmed) > maxURILength || parsed.Scheme != "https" || parsed.Host == "" ||
		parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.Opaque != "" {
		return "", fmt.Errorf("%w: %s must be an https URL without credentials, query or fragment", cerrors.ErrInvalidAccount, label)
	}
	return strings.TrimRight(trimmed, "/"), nil
}
