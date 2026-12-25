// Package mcp reaches the MCP servers a bot uses: a remote one over streamable HTTP, and a local one as a process started on this
// machine by the user's explicit choice. It is built on the official Go SDK. Every call opens its own connection and closes it
// before it returns, so nothing outlives the call.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits and timeouts of the calls. A listing and a call each end at their own deadline; the result and the frames a server sends
// are bounded, so a server cannot fill the memory or the model's context.
const (
	listTimeout     time.Duration = 30 * time.Second
	callTimeout     time.Duration = 2 * time.Minute
	dialTimeout     time.Duration = 10 * time.Second
	terminateWait   time.Duration = 2 * time.Second
	closeWait       time.Duration = 2 * time.Second
	maxFrameBytes   int           = 1 << 20
	maxResultBytes  int           = 64 << 10
	maxListPages    int           = 20
	maxListedTools  int           = 512
	stderrHeadBytes int           = 2 << 10
)

var (
	// errOwnAddress refuses a remote server at the app's own address, the only server the app would reach itself through.
	errOwnAddress = errors.New("the address is this app's own: an MCP server cannot be the app itself")
	// errRedirect refuses every redirect: the token is sent only to the address the server was given.
	errRedirect = errors.New("redirects are not followed: the server must answer at the address it was given")
	// errRefusedCommand refuses a local command whose file lies in a directory no server may run from.
	errRefusedCommand = errors.New("the command is inside a directory no MCP server may run from: the bot's directory or a workspace it can write")
)

// Client reaches MCP servers. own lists the app's own addresses (its listen address and its TLS port): a remote server may not
// reach any of them, on any interface of this machine. A client built with no addresses refuses nothing of that kind.
type Client struct {
	own []netip.AddrPort
}

// NewClient builds the client. own lists the app's own addresses (see Client).
func NewClient(own ...netip.AddrPort) *Client {
	return &Client{own: own}
}

// ListTools connects to the server and returns its tools, bounded, then closes the connection. run is where a local server runs.
func (c *Client) ListTools(ctx context.Context, server models.MCPServer, run outbound.MCPRun) ([]models.MCPTool, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	cn, err := c.connect(ctx, server, run)
	if err != nil {
		return nil, err
	}
	defer cn.close()
	var tools []models.MCPTool
	cursor := ""
	for page := 0; page < maxListPages; page++ {
		listed, err := cn.session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			cn.close()
			return nil, cn.explain(fmt.Errorf("list tools: %w", err))
		}
		for _, tool := range listed.Tools {
			if tool == nil {
				continue
			}
			schema, err := json.Marshal(tool.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("read the schema of tool %s: %w", tool.Name, err)
			}
			tools = append(tools, models.MCPTool{Name: tool.Name, Description: tool.Description, InputSchema: schema})
			if len(tools) >= maxListedTools {
				return tools, nil
			}
		}
		if listed.NextCursor == "" {
			break
		}
		cursor = listed.NextCursor
	}
	return tools, nil
}

// refusedBeforeRunning reports whether a JSON-RPC error code means the request was never executed: it could not be parsed, was
// not a request, named no method or carried invalid parameters.
func refusedBeforeRunning(code int64) bool {
	switch code {
	case jsonrpc.CodeParseError, jsonrpc.CodeInvalidRequest, jsonrpc.CodeMethodNotFound, jsonrpc.CodeInvalidParams:
		return true
	}
	return false
}

// CallTool connects to the server, calls the tool with the arguments and returns its text, bounded, then closes the connection.
// A tool that reports an error is an error whose message is the text the tool gave.
func (c *Client) CallTool(ctx context.Context, server models.MCPServer, run outbound.MCPRun, tool string, args json.RawMessage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// Arguments that are not JSON cannot be sent: the call is refused before a server is started.
	if len(args) > 0 && !json.Valid(args) {
		return "", fmt.Errorf("call %s: the arguments are not JSON, so the call was not sent", tool)
	}
	cn, err := c.connect(ctx, server, run)
	if err != nil {
		return "", err
	}
	defer cn.close()
	result, err := cn.session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		cn.close()
		// Only the protocol's own refusals happen before a tool runs. Any other error answer can follow a side effect.
		var refused *jsonrpc.Error
		if errors.As(err, &refused) && refusedBeforeRunning(refused.Code) {
			return "", cn.explain(fmt.Errorf("call %s: the server answered with an error, so the tool did not run: %w", tool, err))
		}
		// Any other failure comes after the request was sent, so the tool may have run: an answer that is too large or cut is not read.
		return "", cn.explain(fmt.Errorf("call %s: the request was sent, so the tool may have run, but its answer was not read: %w", tool, err))
	}
	text := contentText(result.Content)
	if result.IsError {
		return "", fmt.Errorf("the tool reported an error: %s", boundText(text))
	}
	if text == "" && result.StructuredContent != nil {
		encoded, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return "", fmt.Errorf("read the result of %s: %w", tool, err)
		}
		text = string(encoded)
	}
	return boundText(text), nil
}

// serverConn is an open session on a server and the way to end it. close ends the session and everything the server started; it
// runs once. stderr is what a local server wrote, kept for the cause of a failure; a remote server has none.
type serverConn struct {
	session *sdk.ClientSession
	server  models.MCPServer
	stderr  *headWriter
	once    sync.Once
	stop    func()
}

// close ends the session. It is safe to call more than once.
func (c *serverConn) close() {
	c.once.Do(c.stop)
}

// explain adds what a local server wrote to its stderr to err, with the server's values of the secret kind removed. It is called
// after close, when the output is complete.
func (c *serverConn) explain(err error) error {
	if c.stderr == nil {
		return err
	}
	text := stderrText(c.stderr, c.server.Secrets())
	if text == "" {
		return err
	}
	return fmt.Errorf("%w; the server wrote: %s", err, boundText(text))
}

// newStderrCapture returns the buffer of a local server's stderr. It keeps the head plus the length of the longest secret, so a secret
// that starts in the head is whole in the buffer when it is redacted (see stderrText).
func newStderrCapture(secrets []string) *headWriter {
	longest := 0
	for _, secret := range secrets {
		longest = max(longest, len(secret))
	}
	return &headWriter{limit: stderrHeadBytes + longest}
}

// stderrText returns the head of a local server's stderr with its secrets removed, bounded to the head size. A secret that the
// buffer still cuts at its end is removed as well, so no part of a secret is shown.
func stderrText(w *headWriter, secrets []string) string {
	text := redact(w.text(), secrets)
	if w.wasCut() {
		text = trimSecretStart(text, secrets)
	}
	if len(text) > stderrHeadBytes {
		text = text[:stderrHeadBytes]
	}
	return text
}

// trimSecretStart removes from the end of text the longest start of each value, which is what the buffer cut off of a secret.
func trimSecretStart(text string, values []string) string {
	for _, value := range values {
		for k := len(value) - 1; k > 0; k-- {
			if strings.HasSuffix(text, value[:k]) {
				text = text[:len(text)-k]
				break
			}
		}
	}
	return text
}

// redact removes each of the values from text, longest first, so a value that holds another one is removed whole.
func redact(text string, values []string) string {
	ordered := slices.Clone(values)
	slices.SortFunc(ordered, func(a, b string) int { return len(b) - len(a) })
	for _, value := range ordered {
		if value != "" {
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}
	return text
}

// connect opens a session on the server: a remote one over HTTP, a local one as a process. The returned connection ends the
// session and everything the server started.
func (c *Client) connect(ctx context.Context, server models.MCPServer, run outbound.MCPRun) (*serverConn, error) {
	switch server.Kind() {
	case models.MCPRemote:
		return c.connectRemote(ctx, server)
	case models.MCPLocal:
		return c.connectLocal(ctx, server, run)
	default:
		return nil, fmt.Errorf("the server kind %q is not known", server.Kind())
	}
}

// connectRemote opens a streamable HTTP session. The server's address is pinned: it may be any address, loopback included, since
// the user gave it, but no other address is reached, the app's own addresses are refused at dial time, redirects are refused, and
// the token goes in one header on every request. Standalone server pushes are off, so no stream outlives the call.
func (c *Client) connectRemote(ctx context.Context, server models.MCPServer) (*serverConn, error) {
	parsed, err := url.Parse(server.URL())
	if err != nil {
		return nil, fmt.Errorf("the server's URL cannot be read")
	}
	policy := netguard.Policy{Pinned: []netguard.Allow{{Host: parsed.Hostname(), Port: portOf(parsed)}}}
	httpClient := netguard.NewClient(policy, netguard.WithDialer(c.dial))
	httpClient.Timeout = callTimeout
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirect }
	sessionTransport := sessionTransport{next: httpClient.Transport}
	if server.Token() != "" {
		sessionTransport.name, sessionTransport.value = server.AuthHeader(), authValue(server)
	}
	httpClient.Transport = sessionTransport
	transport := &sdk.StreamableClientTransport{
		Endpoint:             server.URL(),
		HTTPClient:           httpClient,
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
		MaxEventSize:         maxFrameBytes,
	}
	session, err := connectSession(ctx, transport)
	if err != nil {
		return nil, fmt.Errorf("connect to the server: %w", err)
	}
	return &serverConn{session: session, server: server, stop: func() { _ = session.Close() }}, nil
}

// connectLocal starts the server's command in the server's own folder (run.Folder), without a shell, with only the PATH of the app and
// the values the server declares. The command is refused when its file lies in a refused directory (see resolveLocalCommand). The
// command leads its own process group, and stopping it kills the group, so what it started dies with it.
func (c *Client) connectLocal(ctx context.Context, server models.MCPServer, run outbound.MCPRun) (*serverConn, error) {
	if run.Folder == "" {
		return nil, errors.New("the server's folder is unknown, so the local server cannot start")
	}
	program, err := resolveLocalCommand(server.Command(), run.Refused)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, program, server.Args()...)
	cmd.Dir = run.Folder
	cmd.Env = minimalEnv(server.Env())
	stderr := newStderrCapture(server.Secrets())
	cmd.Stderr = stderr
	setProcessGroup(cmd)
	// WaitDelay bounds the wait for the server's output once the server has exited, so a child that keeps the stderr open cannot
	// hold the teardown.
	cmd.WaitDelay = closeWait
	transport := &sdk.CommandTransport{Command: cmd, MaxLineLength: maxFrameBytes, TerminateDuration: terminateWait}
	session, err := connectSession(ctx, transport)
	if err != nil {
		killGroup(cmd)
		if text := stderrText(stderr, server.Secrets()); text != "" {
			return nil, fmt.Errorf("start the server: %w: %s", err, boundText(text))
		}
		return nil, fmt.Errorf("start the server: %w", err)
	}
	stop := func() {
		_ = session.Close()
		killGroup(cmd)
	}
	return &serverConn{session: session, server: server, stderr: stderr, stop: stop}, nil
}

// resolveLocalCommand returns the path a local command starts from. A bare name is looked up on the app's PATH; a path is taken as
// it is, links included: a program may choose what to do from the path it is started with, as a Python environment does. It is
// refused when any folder, link or file it goes through lies in a refused directory, where the bot could change it. A refused
// directory that does not exist holds no file and refuses nothing.
func resolveLocalCommand(command string, refused []string) (string, error) {
	// A relative path would resolve against the server's own folder, so it is refused: a stored command of that kind is listed, not run.
	if !filepath.IsAbs(command) && strings.ContainsAny(command, `/\`) {
		return "", fmt.Errorf("the command %s is a relative path: the server's command must be a program name or an absolute path", command)
	}
	path := command
	if !filepath.IsAbs(command) {
		found, err := exec.LookPath(command)
		if err != nil {
			return "", fmt.Errorf("find the command %s: %w", command, err)
		}
		path = found
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("find the command %s: %w", command, err)
	}
	passed, err := pathsPassed(absolute)
	if err != nil {
		return "", fmt.Errorf("find the command %s: %w", command, err)
	}
	for _, dir := range refused {
		real, err := filepath.EvalSymlinks(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("resolve a directory no server may run from: %w", err)
		}
		if slices.ContainsFunc(passed, func(path string) bool { return insideDir(real, path) }) {
			return "", fmt.Errorf("%w (%s)", errRefusedCommand, command)
		}
	}
	return absolute, nil
}

// maxLinkHops bounds the links followed to find a command, as the system does.
const maxLinkHops int = 40

// pathsPassed lists every path that resolving an absolute path goes through: each folder, each link and the file, with the folders
// before them resolved. Whoever can change any of them chooses the program that runs.
func pathsPassed(path string) ([]string, error) {
	root := filepath.VolumeName(path) + string(filepath.Separator)
	split := func(p string) []string {
		return strings.Split(strings.TrimPrefix(filepath.ToSlash(p[len(filepath.VolumeName(p)):]), "/"), "/")
	}
	at, pending, passed, hops := root, split(path), []string{}, 0
	for len(pending) > 0 {
		next := filepath.Join(at, pending[0])
		pending = pending[1:]
		passed = append(passed, next)
		info, err := os.Lstat(next)
		if err != nil {
			return nil, fmt.Errorf("read the path: %w", err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			at = next
			continue
		}
		if hops++; hops > maxLinkHops {
			return nil, errors.New("too many links")
		}
		target, err := os.Readlink(next)
		if err != nil {
			return nil, fmt.Errorf("read the link: %w", err)
		}
		if filepath.IsAbs(target) {
			at = root
		}
		pending = append(split(target), pending...)
	}
	return passed, nil
}

// insideDir reports whether file lies in dir, at any depth. Both are clean absolute paths.
func insideDir(dir string, file string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// connectSession runs the MCP handshake on the transport.
func connectSession(ctx context.Context, transport sdk.Transport) (*sdk.ClientSession, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "iworkflow", Version: "bots"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("handshake: %w", err)
	}
	return session, nil
}

// dial opens a connection to a literal address the guard allowed. An address of the app itself is refused on every interface, so
// a remote server cannot reach the app by a name or a numeric form that resolves to it.
func (c *Client) dial(ctx context.Context, network string, address string) (net.Conn, error) {
	host, rawPort, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse address %q: %w", address, err)
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		return nil, fmt.Errorf("parse port %q: %w", rawPort, err)
	}
	if ip, err := netip.ParseAddr(host); err == nil && c.isOwn(ip.Unmap(), uint16(port)) {
		return nil, errOwnAddress
	}
	dialer := &net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", address, err)
	}
	return conn, nil
}

// isOwn reports whether ip:port is one of the app's own addresses: a loopback or unspecified address, or an address of this
// machine, on a port the app listens on. When the machine's addresses cannot be read, a port the app listens on is refused.
func (c *Client) isOwn(ip netip.Addr, port uint16) bool {
	for _, own := range c.own {
		if own.Port() != port {
			continue
		}
		if ip.IsLoopback() || ip.IsUnspecified() || ip == own.Addr().Unmap() {
			return true
		}
		local, err := localAddrs()
		if err != nil {
			return true
		}
		for _, addr := range local {
			if addr == ip {
				return true
			}
		}
	}
	return false
}

// localAddrs returns the addresses of this machine's interfaces.
func localAddrs() ([]netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("read the machine's addresses: %w", err)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		if ip, ok := netip.AddrFromSlice(ipNet.IP); ok {
			out = append(out, ip.Unmap())
		}
	}
	return out, nil
}

// sessionTransport sends the token in one header on every request, when there is one, and bounds the request that ends a session.
// The SDK ends a session with a DELETE that waits for the server; a server still busy with a call the caller gave up would hold
// the caller for the whole of that wait, so the DELETE gets closeWait and no more.
type sessionTransport struct {
	next  http.RoundTripper
	name  string
	value string
}

// RoundTrip passes a copy of the request on, with the header set and, for a DELETE, the closing bound.
func (s sessionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := req.Context(), context.CancelFunc(func() {})
	if req.Method == http.MethodDelete {
		ctx, cancel = context.WithTimeout(ctx, closeWait)
	}
	clone := req.Clone(ctx)
	if s.name != "" {
		clone.Header.Set(s.name, s.value)
	}
	resp, err := s.next.RoundTrip(clone)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("send the request: %w", err)
	}
	return resp, nil
}

// authValue is the value of the auth header: a bare token for Authorization is a bearer credential.
func authValue(server models.MCPServer) string {
	if strings.EqualFold(server.AuthHeader(), "Authorization") && !strings.Contains(server.Token(), " ") {
		return "Bearer " + server.Token()
	}
	return server.Token()
}

// minimalEnv is the environment of a local server: the app's PATH, so the command is found, and the values the server declares.
// Nothing else of the app's environment is given, and the app's tokens never are.
func minimalEnv(values []models.MCPEnvVar) []string {
	env := []string{"PATH=" + os.Getenv("PATH")}
	for _, item := range values {
		env = append(env, item.Name+"="+item.Value)
	}
	return env
}

// portOf is the port of a URL, the scheme's default when none is written.
func portOf(parsed *url.URL) int {
	if raw := parsed.Port(); raw != "" {
		if port, err := strconv.Atoi(raw); err == nil {
			return port
		}
	}
	if parsed.Scheme == "https" {
		return 443
	}
	return 80
}

// contentText is the text of a result. Content that is not text is left out and said so.
func contentText(content []sdk.Content) string {
	var b strings.Builder
	for i, item := range content {
		if i > 0 {
			b.WriteByte('\n')
		}
		if text, ok := item.(*sdk.TextContent); ok {
			b.WriteString(text.Text)
		} else {
			b.WriteString("[non-text content omitted]")
		}
		if b.Len() > maxResultBytes {
			break
		}
	}
	return b.String()
}

// boundText cuts text to the result limit on a character boundary, and says what was left out.
func boundText(text string) string {
	if len(text) <= maxResultBytes {
		return text
	}
	cut := maxResultBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n[truncated: the result has more than %d bytes and only the first %d are kept]", maxResultBytes, maxResultBytes)
}

// headWriter keeps the first bytes written to it and drops the rest. It is the stderr of a local server: a short head is enough to
// say why it failed, and it never grows.
type headWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
	// cut says the server wrote more than was kept.
	cut bool
}

// Write keeps what fits and reports every byte as written, so the server is never blocked on its stderr.
func (w *headWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	room := max(w.limit-w.buf.Len(), 0)
	if len(p) > room {
		w.cut = true
	} else {
		room = len(p)
	}
	w.buf.Write(p[:room])
	return len(p), nil
}

// wasCut reports whether the server wrote more than was kept.
func (w *headWriter) wasCut() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cut
}

// text returns what was kept.
func (w *headWriter) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(w.buf.String())
}
