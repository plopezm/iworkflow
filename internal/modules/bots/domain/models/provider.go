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
	// KindAnthropic is the native Anthropic API: chat only.
	KindAnthropic ProviderKind = "anthropic"
)

// CredentialKind says what the provider secret is, which decides how it is sent.
type CredentialKind string

const (
	// CredentialAPIKey is a key issued for API access.
	CredentialAPIKey CredentialKind = "api_key"
	// CredentialToken is a bearer token of a subscription (an OAuth-style login token).
	CredentialToken CredentialKind = "token"
)

// DefaultAnthropicURL is used when an Anthropic provider has no base URL.
const DefaultAnthropicURL = "https://api.anthropic.com"

// Provider is a configured model endpoint. The secret (API key or subscription token) is optional, since a local
// server needs none, and never leaves the process through logs: Provider redacts it when logged.
type Provider struct {
	id         string
	name       string
	kind       ProviderKind
	credential CredentialKind
	baseURL    string
	secret     string
}

// NewProvider validates the fields and builds the provider. An empty credential kind means an API key. An
// OpenAI-compatible provider needs an http(s) base URL; an Anthropic one defaults to the public API.
func NewProvider(id string, name string, kind ProviderKind, credential CredentialKind, baseURL string, secret string) (Provider, error) {
	name = strings.TrimSpace(name)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	secret = strings.TrimSpace(secret)
	if credential == "" {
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
	case kind != KindOpenAI && kind != KindAnthropic:
		return Provider{}, invalidProvider(fmt.Sprintf("%q is not a provider kind", kind))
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

// Credential says whether the secret is an API key or a subscription token.
func (p Provider) Credential() CredentialKind { return p.credential }

// BaseURL is the API root, without a trailing slash.
func (p Provider) BaseURL() string { return p.baseURL }

// Secret is the credential sent to the API; empty for a local server.
func (p Provider) Secret() string { return p.secret }

// HasSecret reports whether a credential is stored, so screens can say so without showing it.
func (p Provider) HasSecret() bool { return p.secret != "" }

// AuthHeader returns the HTTP header that carries the secret, or an empty name when there is none. Anthropic
// takes an API key in x-api-key; every other combination is a bearer token.
func (p Provider) AuthHeader() (name string, value string) {
	switch {
	case p.secret == "":
		return "", ""
	case p.kind == KindAnthropic && p.credential == CredentialAPIKey:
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

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func invalidProvider(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidProvider, reason)
}
