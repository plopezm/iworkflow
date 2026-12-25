package bots_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// knowledgeEnv is a bot with the knowledge and memory toolsets, on a real bot file with embeddings. audit records the guard
// that reads files for the sources, and workspaces is the set of workspaces assigned to the bot.
type knowledgeEnv struct {
	t          *testing.T
	bot        models.Bot
	registry   *application.ToolRegistry
	repo       *persistence.Repository
	audit      *guard.MemoryAuditor
	workspaces *[]guard.ExtraRoot
}

// markedWebState says every conversation has read the web, and that no address was seen.
type markedWebState struct{}

func (markedWebState) Marked(context.Context, string, string) (bool, error) { return true, nil }
func (markedWebState) Seen(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (markedWebState) RecordSeen(context.Context, string, string, []string) error { return nil }

func newKnowledgeEnv(t *testing.T, cfg tools.WebConfig, state tools.WebState, opts ...netguard.Option) knowledgeEnv {
	t.Helper()
	return buildKnowledgeEnv(t, cfg, state, nil, opts...)
}

// buildKnowledgeEnv builds the knowledge env. The bot has the integrations toolset only when integrations is given. The files
// of the sources are read by a guard that refuses, and never asks, for a path outside the bot's directory and the assigned
// workspaces.
func buildKnowledgeEnv(t *testing.T, cfg tools.WebConfig, state tools.WebState, integrations *application.Integrations, opts ...netguard.Option) knowledgeEnv {
	t.Helper()
	return buildKnowledgeEnvWith(t, nil, cfg, state, integrations, opts...)
}

// buildKnowledgeEnvWith is buildKnowledgeEnv with the embeddings given; nil keeps the keyword embedder of the memory tests.
func buildKnowledgeEnvWith(t *testing.T, embedders outbound.Embedders, cfg tools.WebConfig, state tools.WebState, integrations *application.Integrations, opts ...netguard.Option) knowledgeEnv {
	t.Helper()
	ctx := context.Background()
	env := newMemoryEnv(t)
	if embedders != nil {
		env.deps.Embedders = embedders
	}
	toolsets := []models.Toolset{models.ToolKnowledge, models.ToolMemory}
	if integrations != nil {
		toolsets = append(toolsets, models.ToolIntegrations)
	}
	bot, err := models.NewBot("kn", models.BotSpec{
		Name: "Kn", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Embedding: models.ModelRef{ProviderID: "p", Model: "emb-1"},
		Workdir: t.TempDir(), Toolsets: toolsets,
	})
	require.NoError(t, err)
	require.NoError(t, env.repo.SaveBot(ctx, bot))

	cfg.Guard = webGuard(t)
	if state == nil {
		state = application.NewWebState(env.deps)
	}
	cfg.State = state

	workspaces := &[]guard.ExtraRoot{}
	audit := guard.NewMemoryAuditor()
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	ingest, err := guard.NewGuard(guard.Config{
		Roots: tools.NewBotRoots(env.repo, unusedDataFolder), Store: tools.NoPromptPermissions(store), Auditor: audit, Clock: toolClock{},
		Extra: func(context.Context, string) ([]guard.ExtraRoot, error) { return *workspaces, nil },
	})
	require.NoError(t, err)
	reach := tools.KnowledgeReach{Guard: ingest, Roots: tools.NewBotRoots(env.repo, unusedDataFolder), Integrations: integrations}
	knowledge, err := tools.NewKnowledgeTools(cfg, application.NewKnowledgeUses(env.deps.By(models.ActorBot)), reach, append(lanNetwork(), opts...)...)
	require.NoError(t, err)
	return knowledgeEnv{
		t: t, bot: bot, repo: env.repo, audit: audit, workspaces: workspaces,
		registry: application.NewToolRegistry(knowledge, application.NewMemoryTools(env.deps), application.NewKnowledgeSearchTools(env.deps)),
	}
}

// call runs a tool of the bot with the arguments, as the model would.
func (e knowledgeEnv) call(ctx context.Context, name string, args map[string]any) (string, error) {
	e.t.Helper()
	tool := e.tool(ctx, name)
	raw, err := json.Marshal(args)
	require.NoError(e.t, err)
	return tool.Execute(ctx, raw)
}

func (e knowledgeEnv) tool(ctx context.Context, name string) outbound.Tool {
	e.t.Helper()
	for _, tool := range e.registry.For(ctx, e.bot) {
		if tool.Name() == name {
			return tool
		}
	}
	e.t.Fatalf("tool %q is not offered to the bot", name)
	return nil
}

// sourceID returns the id of the source named by label in the output of the list action.
func sourceID(t *testing.T, listed string, label string) string {
	t.Helper()
	for _, line := range strings.Split(listed, "\n") {
		if strings.HasSuffix(line, label) {
			return strings.Fields(line)[1]
		}
	}
	t.Fatalf("no source %q in:\n%s", label, listed)
	return ""
}

func TestKnowledgeToolIsOfferedOnlyWithItsToolset(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	names := func(bot models.Bot) []string {
		var out []string
		for _, tool := range env.registry.For(context.Background(), bot) {
			out = append(out, tool.Name())
		}
		return out
	}
	assert.Contains(t, names(env.bot), "knowledge")

	plain, err := models.NewBot("plain", models.BotSpec{Name: "Plain", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/plain"})
	require.NoError(t, err)
	assert.NotContains(t, names(plain), "knowledge", "a bot without the toolset is not offered the tool")
}

func TestKnowledgeTextSourceIsRecalledWithItsSourceAndCanBeReplacedAndRemoved(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": "Sprint notes", "content": "alpha release plan"})
	require.NoError(t, err)
	assert.Contains(t, out, "Sprint notes")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "text: Sprint notes", "a recalled chunk carries its source")
	assert.Contains(t, found, "alpha release plan")

	_, err = env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": "Sprint notes", "content": "gamma replacement"})
	require.NoError(t, err)
	found, err = env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.NotContains(t, found, "alpha release plan", "the old chunks are gone")

	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(listed, "text: Sprint notes"), "one source after the second ingest")

	_, err = env.call(ctx, "knowledge", map[string]any{"action": "remove", "id": sourceID(t, listed, "text: Sprint notes")})
	require.NoError(t, err)
	found, err = env.call(ctx, "memory_search", map[string]any{"query": "gamma"})
	require.NoError(t, err)
	assert.NotContains(t, found, "gamma replacement", "a removed source is no longer recalled")
	listed, err = env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed, "removing the memory removes its source")
}

// PRESERVE: a plain memory is still listed by memory_search exactly as before, without a source label.
func TestMemorySearchLineOfAPlainMemoryIsUnchanged(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	_, err := env.call(ctx, "memory", map[string]any{"action": "add", "content": "alpha plain note"})
	require.NoError(t, err)

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	lines := strings.Split(found, "\n")
	require.Len(t, lines, 2)
	assert.Regexp(t, `^- \[[^\]]+#0\] alpha plain note$`, lines[1])
}

func TestKnowledgeTextOverTheBoundIsCutAndSaid(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	long := strings.Repeat("alpha ", models.MaxKnowledgeLength)

	out, err := env.call(context.Background(), "knowledge", map[string]any{"action": "add", "kind": "text", "name": "Long", "content": long})
	require.NoError(t, err)
	assert.Contains(t, out, "cut", "the result says the source was cut")
}

func TestKnowledgeURLIsFetchedThroughTheWebGuardAndIngested(t *testing.T) {
	srv := webServer(t, webText("alpha from the page"))
	env := newKnowledgeEnv(t, allowServer(t, srv), nil)
	ctx := context.Background()
	page := lanURL(srv.URL + "/guide")

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "url", "url": page})
	require.NoError(t, err)

	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, listed, "url: http://"+lanHost, "the source is recorded with its address")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha from the page")
	assert.Contains(t, found, "url: http://"+lanHost)

	ext, ok := env.tool(ctx, "knowledge").(outbound.ExternalReader)
	require.True(t, ok, "the tool says when a call reads external content")
	assert.True(t, ext.ReadsExternal(json.RawMessage(`{"action":"add","kind":"url","url":"https://example.com"}`)))
	assert.False(t, ext.ReadsExternal(json.RawMessage(`{"action":"add","kind":"text","name":"n","content":"c"}`)))
	assert.False(t, ext.ReadsExternal(json.RawMessage(`{"action":"list"}`)))
}

func TestKnowledgeURLNeedsThePermissionOfAMarkedConversationForAnUnseenAddress(t *testing.T) {
	hits := 0
	srv := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		webText("alpha")(w, r)
	})
	env := newKnowledgeEnv(t, allowServer(t, srv), markedWebState{})
	ctx := application.WithRunScope(context.Background(), application.RunScope{BotID: "kn", SessionID: "s1"})

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "url", "url": lanURL(srv.URL + "/unseen")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the user must allow this request first")
	assert.Zero(t, hits, "the page is not requested before the user allows it")
}

func TestKnowledgeRefusesAnEmptyNameAndAnUnknownAction(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": " ", "content": "alpha"})
	assert.Error(t, err)
	_, err = env.call(ctx, "knowledge", map[string]any{"action": "edit"})
	assert.ErrorContains(t, err, "add, list or remove")
}
