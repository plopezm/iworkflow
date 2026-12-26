package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// MCPKind tells whether an MCP server is reached over HTTP or started on this machine as a local process.
type MCPKind string

const (
	// MCPRemote is a server reached through its streamable HTTP URL.
	MCPRemote MCPKind = "remote"
	// MCPLocal is a server started from a command, with its arguments and environment.
	MCPLocal MCPKind = "local"
)

// Limits of an MCP server definition. They keep a server from filling the model's context or the disk.
const (
	mcpIDPrefix         = "mcp_"
	maxMCPNameRunes     = 80
	maxMCPURLBytes      = 2048
	maxMCPTokenBytes    = 4096
	maxMCPCommandBytes  = 512
	maxMCPArgs          = 64
	maxMCPArgBytes      = 1024
	maxMCPEnv           = 32
	maxMCPEnvValueBytes = 4096
	maxMCPReadTools     = 256
	maxMCPToolNameBytes = 256
	// defaultAuthHeader is the header a token is sent in when none is named.
	defaultAuthHeader = "Authorization"
	// maxIdentifierLen is the longest safe identifier: a server id or an action name (see ValidIntegrationName).
	maxIdentifierLen = 48
)

// mcpEnvName is a legal environment variable name.
var mcpEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// mcpHeaderName is a legal HTTP header name for the token.
var mcpHeaderName = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// mcpRevision is a legal revision: a random token of letters, digits and '-', as the id generator makes them.
var mcpRevision = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// MCPEnvVar is one environment value of a local server. Its value is a secret; its name is not.
type MCPEnvVar struct {
	Name  string
	Value string
}

// MCPServerSpec is an MCP server as the user defines it. A remote server takes URL, AuthHeader and Token; a local one takes
// Command, Args and Env. ReadTools lists the tool names the user marked as read: every other tool is a write.
type MCPServerSpec struct {
	Name       string
	Kind       MCPKind
	Enabled    bool
	URL        string
	AuthHeader string
	Token      string
	Command    string
	Args       []string
	Env        []MCPEnvVar
	ReadTools  []string
}

// MCPServer is a validated MCP server of one bot. Its id is stored and never changes, so renaming keeps the server and the
// grants on its tools. The token and the environment values are secrets: the model never sees them (see Secrets).
type MCPServer struct {
	id         string
	botID      string
	name       string
	kind       MCPKind
	enabled    bool
	url        string
	authHeader string
	token      string
	command    string
	args       []string
	env        []MCPEnvVar
	readTools  []string
	revision   string
}

// NewMCPServer validates the definition and builds the server. The id must be an MCP server id (see NewMCPServerID). The
// environment is stored sorted by name, and the read tools sorted without duplicates. Errors name the field, never a value.
func NewMCPServer(id string, botID string, spec MCPServerSpec) (MCPServer, error) {
	return newMCPServer(id, botID, spec, false)
}

// RebuildMCPServer rebuilds a server stored before the rules of NewMCPServer, so that it still lists and loads. The only rule it skips
// is the one against a relative command: such a command is kept as stored and is refused when the server would run (see the MCP
// client). Every other rule applies.
func RebuildMCPServer(id string, botID string, spec MCPServerSpec) (MCPServer, error) {
	return newMCPServer(id, botID, spec, true)
}

func newMCPServer(id string, botID string, spec MCPServerSpec, stored bool) (MCPServer, error) {
	if !strings.HasPrefix(id, mcpIDPrefix) || !ValidIntegrationName(id) {
		return MCPServer{}, invalidMCP("the id %q is not an MCP server id", id)
	}
	if err := ValidateID(botID); err != nil {
		return MCPServer{}, fmt.Errorf("%w: %w", berrors.ErrInvalidMCPServer, err)
	}
	name := strings.TrimSpace(spec.Name)
	switch {
	case name == "":
		return MCPServer{}, invalidMCP("the name is required")
	case utf8.RuneCountInString(name) > maxMCPNameRunes:
		return MCPServer{}, invalidMCP("the name is longer than %d characters", maxMCPNameRunes)
	case containsControl(name):
		return MCPServer{}, invalidMCP("the name has a control character")
	}
	readTools, err := cleanReadTools(spec.ReadTools)
	if err != nil {
		return MCPServer{}, err
	}
	server := MCPServer{id: id, botID: botID, name: name, kind: spec.Kind, enabled: spec.Enabled, readTools: readTools}
	switch spec.Kind {
	case MCPRemote:
		if spec.Command != "" || len(spec.Args) > 0 || len(spec.Env) > 0 {
			return MCPServer{}, invalidMCP("a remote server takes no command, arguments or environment")
		}
		err = server.setRemote(spec)
	case MCPLocal:
		if spec.URL != "" || spec.AuthHeader != "" || spec.Token != "" {
			return MCPServer{}, invalidMCP("a local server takes no URL or token")
		}
		err = server.setLocal(spec, stored)
	default:
		return MCPServer{}, invalidMCP("the kind must be remote or local")
	}
	if err != nil {
		return MCPServer{}, err
	}
	return server, nil
}

// setRemote checks the URL and the token of a remote server. The URL is https, or http to a loopback host; it has no user
// information and no fragment. A token is printable ASCII and is sent in AuthHeader (Authorization by default).
func (s *MCPServer) setRemote(spec MCPServerSpec) error {
	raw := strings.TrimSpace(spec.URL)
	if raw == "" || len(raw) > maxMCPURLBytes || containsControl(raw) {
		return invalidMCP("the URL is required, at most %d bytes, with no line break", maxMCPURLBytes)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return invalidMCP("the URL cannot be read")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
	case "http":
		if !isLoopbackHost(parsed.Hostname()) {
			return invalidMCP("use https; plain http is allowed only for a loopback host")
		}
	default:
		return invalidMCP("the URL must be http or https")
	}
	if parsed.Hostname() == "" {
		return invalidMCP("the URL has no host")
	}
	if parsed.User != nil {
		return invalidMCP("the URL must not carry user information; put the token in the token field")
	}
	if parsed.Fragment != "" || parsed.RawFragment != "" {
		return invalidMCP("the URL must not have a fragment")
	}
	s.url = raw
	token := strings.TrimSpace(spec.Token)
	header := strings.TrimSpace(spec.AuthHeader)
	if token == "" {
		if header != "" {
			return invalidMCP("an auth header needs a token")
		}
		return nil
	}
	if len(token) > maxMCPTokenBytes || !printableASCII(token) {
		return invalidMCP("the token must be printable ASCII, at most %d bytes", maxMCPTokenBytes)
	}
	if header == "" {
		header = defaultAuthHeader
	}
	if !mcpHeaderName.MatchString(header) {
		return invalidMCP("the auth header name is not valid")
	}
	s.token = token
	s.authHeader = header
	return nil
}

// setLocal checks the command, its arguments and its environment. The command is run without a shell, so it is one program
// name or path. An environment name is never one the app owns (IWF_...), and every value is required and on one line.
func (s *MCPServer) setLocal(spec MCPServerSpec, stored bool) error {
	command := strings.TrimSpace(spec.Command)
	if command == "" || len(command) > maxMCPCommandBytes || containsControl(command) {
		return invalidMCP("the command is required, at most %d bytes, with no line break", maxMCPCommandBytes)
	}
	// A relative path would resolve against the server's own folder, so the command is a bare program name or an absolute path.
	if !stored && !filepath.IsAbs(command) && strings.ContainsAny(command, `/\`) {
		return invalidMCP("the command is a program name or an absolute path, not a relative path")
	}
	if len(spec.Args) > maxMCPArgs {
		return invalidMCP("at most %d arguments", maxMCPArgs)
	}
	for i, arg := range spec.Args {
		if len(arg) > maxMCPArgBytes || strings.ContainsAny(arg, "\x00\n\r") {
			return invalidMCP("argument %d is not valid: at most %d bytes, on one line", i+1, maxMCPArgBytes)
		}
	}
	if len(spec.Env) > maxMCPEnv {
		return invalidMCP("at most %d environment values", maxMCPEnv)
	}
	env := make([]MCPEnvVar, 0, len(spec.Env))
	seen := make(map[string]bool, len(spec.Env))
	for _, item := range spec.Env {
		switch {
		case !mcpEnvName.MatchString(item.Name):
			return invalidMCP("the environment name %q is not valid", item.Name)
		case strings.HasPrefix(strings.ToUpper(item.Name), "IWF_"):
			return invalidMCP("the IWF_ names belong to the app and are never given to a server")
		case seen[item.Name]:
			return invalidMCP("the environment name %q is given twice", item.Name)
		case item.Value == "" || len(item.Value) > maxMCPEnvValueBytes || strings.ContainsAny(item.Value, "\x00\n\r"):
			return invalidMCP("the value of %s is required, at most %d bytes, on one line", item.Name, maxMCPEnvValueBytes)
		}
		seen[item.Name] = true
		env = append(env, item)
	}
	sort.Slice(env, func(a, b int) bool { return env[a].Name < env[b].Name })
	s.command = command
	s.args = append([]string{}, spec.Args...)
	s.env = env
	return nil
}

// ID is the stored id of the server, the name the model uses for its integration.
func (s MCPServer) ID() string { return s.id }

// BotID is the bot the server belongs to.
func (s MCPServer) BotID() string { return s.botID }

// Name is the label the user gave the server.
func (s MCPServer) Name() string { return s.name }

// Kind tells whether the server is remote or local.
func (s MCPServer) Kind() MCPKind { return s.kind }

// Enabled reports whether the bot uses the server.
func (s MCPServer) Enabled() bool { return s.enabled }

// URL is the address of a remote server.
func (s MCPServer) URL() string { return s.url }

// AuthHeader is the header the token is sent in; empty when there is no token.
func (s MCPServer) AuthHeader() string { return s.authHeader }

// Token is the secret of a remote server. It is for the client adapter only; it is never shown to the model or the user.
func (s MCPServer) Token() string { return s.token }

// HasToken reports whether a token is stored, without revealing it.
func (s MCPServer) HasToken() bool { return s.token != "" }

// Command is the program a local server runs; it is never run through a shell.
func (s MCPServer) Command() string { return s.command }

// Args are the arguments of a local server, in order.
func (s MCPServer) Args() []string { return append([]string{}, s.args...) }

// Env is the environment of a local server, sorted by name. The values are secrets.
func (s MCPServer) Env() []MCPEnvVar { return append([]MCPEnvVar{}, s.env...) }

// ReadTools are the tool names the user marked as read, sorted.
func (s MCPServer) ReadTools() []string { return append([]string{}, s.readTools...) }

// Revision is the token that names this definition of the server. It changes whenever the server's identity changes (see
// WithRevision), so a new definition is a new scope for its grants.
func (s MCPServer) Revision() string { return s.revision }

// WithRevision returns the server with the revision set. The application gives a new revision to every new server and to every
// edit that changes what the server is or what it is given; the revision is random and never reused, so an edit that returns to an
// earlier definition is still a new one. A revision is refused when it is empty or not a plain token.
func (s MCPServer) WithRevision(revision string) (MCPServer, error) {
	if !mcpRevision.MatchString(revision) {
		return MCPServer{}, invalidMCP("the revision is not valid")
	}
	s.revision = revision
	return s, nil
}

// WithReadTools returns the server with its read marks set to names, checked as NewMCPServer checks them. A changed target clears them.
func (s MCPServer) WithReadTools(names []string) (MCPServer, error) {
	readTools, err := cleanReadTools(names)
	if err != nil {
		return MCPServer{}, err
	}
	s.readTools = readTools
	return s, nil
}

// IsRead reports whether the user marked the tool as read; a read tool runs without asking.
func (s MCPServer) IsRead(tool string) bool {
	for _, name := range s.readTools {
		if name == tool {
			return true
		}
	}
	return false
}

// Secrets returns every value that must never reach the model or the user: the token, each environment value and, for a URL
// with a query, the whole URL and each query value (a key in the query is echoed alone as often as in the URL).
func (s MCPServer) Secrets() []string {
	var values []string
	if s.token != "" {
		values = append(values, s.token)
	}
	for _, item := range s.env {
		values = append(values, item.Value)
	}
	if parsed, err := url.Parse(s.url); err == nil && parsed.RawQuery != "" {
		values = append(values, s.url)
		for _, queryValues := range parsed.Query() {
			for _, value := range queryValues {
				if value != "" {
					values = append(values, value)
				}
			}
		}
		// The values as they are written too: a server may echo the URL with a value still percent-encoded.
		for _, part := range strings.Split(parsed.RawQuery, "&") {
			if _, raw, found := strings.Cut(part, "="); found && raw != "" && !slices.Contains(values, raw) {
				values = append(values, raw)
			}
		}
	}
	return values
}

// Fingerprint identifies the server for the approval scope: its id, its revision, and the parts of its identity that name the
// server, with the values of the URL's query, the token and the environment left out, so no secret reaches a scope. The revision
// changes with every edit that changes the server's identity (see WithRevision), so an edited server is a new scope. It uses only
// hexadecimal characters after "srv-".
func (s MCPServer) Fingerprint() string {
	names := make([]string, 0, len(s.env))
	for _, item := range s.env {
		names = append(names, item.Name)
	}
	args, _ := json.Marshal(s.args)
	parts := []string{s.id, s.revision, string(s.kind), fingerprintURL(s.url), s.authHeader, s.command, string(args), strings.Join(names, ",")}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "srv-" + hex.EncodeToString(sum[:12])
}

// NewMCPServerID returns the id of a new server named name: "mcp_" and the name made of lower-case letters, digits and '_',
// made unique among the ids taken (a suffix _2, _3... is added when needed).
func NewMCPServerID(name string, taken func(string) bool) string {
	return uniqueIdentifier(mcpIDPrefix+sanitizeIdentifier(name, "server"), taken)
}

// AssignActionNames gives each tool name an action name that is safe in an approval scope; result[i] names names[i]. A name that
// is already a valid action name keeps itself. Any other name gets its cleaned form and a suffix made of a hash of the original
// name, so the action name of a tool depends on that tool alone: a server that adds, removes or renames other tools does not move
// the grants on this one. The sorted order only resolves an unlikely clash between two hashes.
func AssignActionNames(names []string) []string {
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return names[order[a]] < names[order[b]] })
	taken := make(map[string]bool, len(names))
	out := make([]string, len(names))
	for _, i := range order {
		name := uniqueIdentifier(actionNameOf(names[i]), func(candidate string) bool { return taken[candidate] })
		taken[name] = true
		out[i] = name
	}
	return out
}

// actionNameOf is the action name of one tool name before any clash is resolved: the name itself when it is valid, otherwise its
// cleaned form with "_" and eight hexadecimal characters of the hash of the original name, cut to the identifier limit.
func actionNameOf(name string) string {
	if ValidIntegrationName(name) {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := "_" + hex.EncodeToString(sum[:4])
	base := sanitizeIdentifier(name, "tool")
	if base[0] >= '0' && base[0] <= '9' {
		base = "t_" + base
	}
	if limit := maxIdentifierLen - len(suffix); len(base) > limit {
		base = base[:limit]
	}
	return strings.TrimRight(base, "_") + suffix
}

// RedactURL is a URL with the value of each query parameter replaced, so the screen shows the keys the URL carries and never a
// value. A segment with no '=' is a value on its own, so it is replaced as a whole; an empty segment holds nothing and stays as it is.
// A URL without a query is returned as it is.
func RedactURL(raw string) string {
	base, query, found := strings.Cut(raw, "?")
	if !found || query == "" {
		return raw
	}
	parts := strings.Split(query, "&")
	for i, part := range parts {
		if part == "" {
			continue
		}
		key, _, hasValue := strings.Cut(part, "=")
		if !hasValue {
			parts[i] = RedactedQueryValue
			continue
		}
		parts[i] = key + "=" + RedactedQueryValue
	}
	return base + "?" + strings.Join(parts, "&")
}

// fingerprintURL is the URL as the fingerprint of a server has always read it: a bare query segment keeps its text. It is kept so
// the grants of an existing server do not move when the screen changes how it shows a URL.
func fingerprintURL(raw string) string {
	base, query, found := strings.Cut(raw, "?")
	if !found || query == "" {
		return raw
	}
	parts := strings.Split(query, "&")
	for i, part := range parts {
		key, _, _ := strings.Cut(part, "=")
		parts[i] = key + "=" + RedactedQueryValue
	}
	return base + "?" + strings.Join(parts, "&")
}

// RedactedQueryValue stands for a query value on the screen.
const RedactedQueryValue = "redacted"

// sanitizeIdentifier keeps the lower-case letters and digits of name, joins every other run of characters with one '_', and
// trims the ends. A name with nothing left becomes fallback.
func sanitizeIdentifier(name string, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		return fallback
	}
	return out
}

// uniqueIdentifier returns base, cut to the identifier limit, or base with the first free suffix _2, _3... when taken reports it.
func uniqueIdentifier(base string, taken func(string) bool) string {
	if len(base) > maxIdentifierLen {
		base = base[:maxIdentifierLen]
	}
	candidate := base
	for n := 2; taken != nil && taken(candidate); n++ {
		suffix := "_" + strconv.Itoa(n)
		cut := base
		if len(cut)+len(suffix) > maxIdentifierLen {
			cut = cut[:maxIdentifierLen-len(suffix)]
		}
		candidate = cut + suffix
	}
	return candidate
}

// cleanReadTools checks the read tool names: each non-empty, on one line and bounded; the list is sorted without duplicates.
func cleanReadTools(names []string) ([]string, error) {
	if len(names) > maxMCPReadTools {
		return nil, invalidMCP("at most %d read tools", maxMCPReadTools)
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" || len(name) > maxMCPToolNameBytes || containsControl(name) {
			return nil, invalidMCP("a read tool name is not valid")
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// invalidMCP is the error of a definition that breaks an invariant, with the reason.
func invalidMCP(format string, args ...any) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidMCPServer, fmt.Sprintf(format, args...))
}

// containsControl reports whether s has a control character (a line break, a tab or a non-printing rune).
func containsControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// printableASCII reports whether every byte of s is a printable ASCII character or a space.
func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// isLoopbackHost reports whether host is localhost or a loopback address.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
