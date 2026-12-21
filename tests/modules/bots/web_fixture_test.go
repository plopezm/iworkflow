package bots_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// webBotID is the id of the bot the web fixtures run as.
const webBotID string = "webbot"

// fakeFetchExceptions grants the same exceptions to every bot.
type fakeFetchExceptions struct {
	allowed []outbound.FetchException
}

// AllowedFor returns the fixed exceptions, whatever the bot.
func (f fakeFetchExceptions) AllowedFor(_ context.Context, _ string) []outbound.FetchException {
	return f.allowed
}

// webFixture is one bot with the web toolset and the registry that offers its tools.
type webFixture struct {
	t        *testing.T
	bot      models.Bot
	registry *application.ToolRegistry
}

// newWebBot builds a bot with the given toolsets and a directory of its own.
func newWebBot(t *testing.T, toolsets ...models.Toolset) models.Bot {
	t.Helper()
	bot, err := models.NewBot(webBotID, models.BotSpec{
		Name: "Web", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: t.TempDir(), Toolsets: toolsets,
	})
	require.NoError(t, err)
	return bot
}

// newWebFixture builds the web tools with cfg and netguard options, for a bot with the web toolset.
func newWebFixture(t *testing.T, cfg tools.WebConfig, opts ...netguard.Option) webFixture {
	t.Helper()
	return webFixture{
		t:        t,
		bot:      newWebBot(t, models.ToolWeb),
		registry: application.NewToolRegistry(tools.NewWebTools(cfg, opts...)),
	}
}

// tool returns the offered tool with the given name.
func (f webFixture) tool(name string) outbound.Tool {
	f.t.Helper()
	for _, tool := range f.registry.For(context.Background(), f.bot) {
		if tool.Name() == name {
			return tool
		}
	}
	f.t.Fatalf("tool %q is not offered to the bot", name)
	return nil
}

// call runs the named tool with args encoded as JSON and returns its output and error, as the run loop sees them.
func (f webFixture) call(name string, args map[string]any) (string, error) {
	f.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(f.t, err)
	return f.callRaw(name, string(raw))
}

// callRaw runs the named tool with the raw JSON arguments, which may be malformed on purpose.
func (f webFixture) callRaw(name string, raw string) (string, error) {
	f.t.Helper()
	return f.tool(name).Execute(context.Background(), json.RawMessage(raw))
}

// webServer starts a plain HTTP server on the loopback address and stops it with the test.
func webServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

// webText serves body as text/plain.
func webText(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}
}

// webHostPort returns the exception for the host and port of rawURL: the form an operator writes.
func webHostPort(t *testing.T, rawURL string) outbound.FetchException {
	t.Helper()
	u, err := url.Parse(rawURL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return outbound.FetchException{Host: u.Hostname(), Port: port}
}

// allowServer returns the web configuration that lets the bot fetch srv through its exact host and port.
func allowServer(t *testing.T, srv *httptest.Server) tools.WebConfig {
	t.Helper()
	return tools.WebConfig{Exceptions: fakeFetchExceptions{allowed: []outbound.FetchException{webHostPort(t, srv.URL)}}}
}

// webNames lists the names of the tools, in order.
func webNames(list []outbound.Tool) []string {
	names := make([]string, 0, len(list))
	for _, tool := range list {
		names = append(names, tool.Name())
	}
	return names
}

// newSearchProvider builds the search provider for cfg, failing the test on a configuration error.
func newSearchProvider(t *testing.T, cfg tools.SearchConfig) outbound.SearchProvider {
	t.Helper()
	provider, err := tools.NewSearchProvider(cfg)
	require.NoError(t, err)
	require.NotNil(t, provider)
	return provider
}
