// Package models holds the entities of the bots module.
package models

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxNameLength is the longest bot or provider name, in characters.
const maxNameLength = 80

// ProviderKind is the wire protocol a provider speaks.
type ProviderKind string

const (
	// KindOpenAI is any OpenAI-compatible API (OpenAI, Ollama, LM Studio...): chat and embeddings.
	KindOpenAI ProviderKind = "openai"
	// KindAnthropic is the native Anthropic API: chat only, with an API key.
	KindAnthropic ProviderKind = "anthropic"
	// KindClaudeCode runs the Claude Code CLI installed on this machine in print mode, with the login the user already
	// has. It is chat only. It stores no secret and no base URL: iworkflow never reads or sends a subscription token.
	KindClaudeCode ProviderKind = "claude-code"
	// KindCodex runs the Codex CLI installed on this machine non-interactively, with the login the user already has. Like
	// claude-code it is chat only, and it stores no secret and no base URL.
	KindCodex ProviderKind = "codex"
)

// CredentialKind says what the provider secret is, which decides how it is sent.
type CredentialKind string

const (
	// CredentialAPIKey is a key issued for API access.
	CredentialAPIKey CredentialKind = "api_key"
	// CredentialToken is a bearer token of an OpenAI-compatible API. Anthropic subscription tokens are retired (see
	// Provider.Retired).
	CredentialToken CredentialKind = "token"
	// CredentialNone means the provider stores no secret: the claude-code kind, whose login the claude CLI keeps.
	CredentialNone CredentialKind = "none"
)

// DefaultAnthropicURL is used when an Anthropic provider has no base URL.
const DefaultAnthropicURL = "https://api.anthropic.com"

// Provider is a configured model endpoint. The secret (an API key or an OpenAI-compatible token) is optional, since a
// local server needs none, and never leaves the process through logs: Provider redacts it when logged. A claude-code
// provider has no secret at all.
type Provider struct {
	id         string
	name       string
	kind       ProviderKind
	credential CredentialKind
	baseURL    string
	secret     string
}

// NewProvider validates the fields and builds the provider. An empty credential kind means an API key, except for
// claude-code, which takes none: its credential is CredentialNone, and it keeps no base URL (one given is dropped). An
// OpenAI-compatible provider needs an http(s) base URL; an Anthropic one defaults to the public API. A new Anthropic
// subscription token is refused: see Retired.
func NewProvider(id string, name string, kind ProviderKind, credential CredentialKind, baseURL string, secret string) (Provider, error) {
	return newProvider(id, name, kind, credential, baseURL, secret, false)
}

// RestoreProvider rebuilds a provider from storage with the invariants of NewProvider, except that a stored Anthropic
// subscription token stays readable. Refusing it would make the whole provider list unreadable. The token is retired:
// Provider.Retired reports it and nothing sends it.
func RestoreProvider(id string, name string, kind ProviderKind, credential CredentialKind, baseURL string, secret string) (Provider, error) {
	return newProvider(id, name, kind, credential, baseURL, secret, true)
}

func newProvider(id string, name string, kind ProviderKind, credential CredentialKind, baseURL string, secret string, restoring bool) (Provider, error) {
	name = strings.TrimSpace(name)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	secret = strings.TrimSpace(secret)
	switch {
	case IsSubscription(kind):
		if credential != "" && credential != CredentialNone {
			return Provider{}, invalidProvider(fmt.Sprintf("a %s provider has no credential kind: the %s CLI keeps its own login", kind, kind))
		}
		credential, baseURL = CredentialNone, ""
	case credential == "":
		credential = CredentialAPIKey
	}
	if kind == KindAnthropic && baseURL == "" {
		baseURL = DefaultAnthropicURL
	}
	switch {
	case strings.TrimSpace(id) == "":
		return Provider{}, invalidProvider("the id is required")
	case name == "":
		return Provider{}, invalidProvider("the name is required")
	case utf8.RuneCountInString(name) > maxNameLength:
		return Provider{}, invalidProvider("the name is too long")
	case kind != KindOpenAI && kind != KindAnthropic && !IsSubscription(kind):
		return Provider{}, invalidProvider(fmt.Sprintf("%q is not a provider kind", kind))
	case IsSubscription(kind) && secret != "":
		return Provider{}, invalidProvider(fmt.Sprintf("a %s provider stores no secret: the %s CLI keeps the login", kind, kind))
	case kind == KindAnthropic && credential == CredentialToken && !restoring:
		return Provider{}, invalidProvider("Anthropic providers take an API key: a subscription token is no longer sent, so use a claude-code provider for a subscription login")
	case IsSubscription(kind):
		// The CLI is local: there is no base URL to check.
	case credential != CredentialAPIKey && credential != CredentialToken:
		return Provider{}, invalidProvider(fmt.Sprintf("%q is not a credential kind", credential))
	case !isHTTPURL(baseURL):
		return Provider{}, invalidProvider("the base URL must be an http(s) URL")
	}
	return Provider{id: id, name: name, kind: kind, credential: credential, baseURL: baseURL, secret: secret}, nil
}

// ID is the stable identifier of the provider.
func (p Provider) ID() string { return p.id }

// Name is the label of the provider.
func (p Provider) Name() string { return p.name }

// Kind is the protocol of the provider.
func (p Provider) Kind() ProviderKind { return p.kind }

// Credential says whether the secret is an API key or a token, or CredentialNone for a claude-code provider.
func (p Provider) Credential() CredentialKind { return p.credential }

// BaseURL is the API root, without a trailing slash; empty for claude-code.
func (p Provider) BaseURL() string { return p.baseURL }

// Secret is the credential sent to the API; empty for a local server and for claude-code.
func (p Provider) Secret() string { return p.secret }

// HasSecret reports whether a credential is stored, so screens can say so without showing it.
func (p Provider) HasSecret() bool { return p.secret != "" }

// Retired reports whether the provider carries an Anthropic subscription token. That credential is no longer sent: the
// Anthropic API takes an API key, and a subscription login is used through a claude-code provider instead. A stored
// retired provider can be read, edited and deleted, but a chat call through it is refused.
func (p Provider) Retired() bool { return p.kind == KindAnthropic && p.credential == CredentialToken }

// AuthHeader returns the HTTP header that carries the secret, or an empty name when none is sent. Anthropic takes an
// API key in x-api-key; an OpenAI-compatible provider sends a bearer token. A claude-code provider sends no header
// (it has no HTTP call) and a retired token is never sent.
func (p Provider) AuthHeader() (name string, value string) {
	switch {
	case p.secret == "", IsSubscription(p.kind), p.Retired():
		return "", ""
	case p.kind == KindAnthropic:
		return "x-api-key", p.secret
	default:
		return "Authorization", "Bearer " + p.secret
	}
}

// SupportsEmbeddings reports whether the protocol offers an embeddings endpoint.
func (p Provider) SupportsEmbeddings() bool { return p.kind == KindOpenAI }

// LogValue keeps the secret out of structured logs.
func (p Provider) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", p.id), slog.String("name", p.name), slog.String("kind", string(p.kind)),
		slog.String("credential", string(p.credential)), slog.String("base_url", p.baseURL), slog.Bool("has_secret", p.HasSecret()),
	)
}

// String never includes the secret.
func (p Provider) String() string { return fmt.Sprintf("provider %s (%s)", p.name, p.kind) }

// GoString is the %#v form. It is the same redacted text as String, so a dump of a struct never shows the secret.
func (p Provider) GoString() string { return p.String() }

// SameEndpoint reports whether two base URLs reach the same scheme, host and port. The scheme and the host compare without
// case, and a missing port is the default of the scheme (80 for http, 443 for https). Paths do not count. A URL that does
// not parse, or has no scheme, is never the same endpoint.
func SameEndpoint(a string, b string) bool {
	endpointA, okA := endpointOf(a)
	endpointB, okB := endpointOf(b)
	return okA && okB && endpointA == endpointB
}

func endpointOf(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}
	scheme := asciiLower(parsed.Scheme)
	port := parsed.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		default:
			return "", false
		}
	}
	return scheme + "://" + asciiLower(parsed.Hostname()) + ":" + port, true
}

// asciiLower folds the ASCII letters only. strings.ToLower also folds non-ASCII letters, and U+0130 (İ) folds to "i":
// "openİ.com" would then equal "openi.com", although the HTTP client dials it as another host. Non-ASCII bytes stay as they
// are, so two hosts the client reaches differently never compare equal.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func invalidProvider(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidProvider, reason)
}
