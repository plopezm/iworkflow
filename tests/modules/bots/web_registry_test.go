package bots_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

func TestWebToolsAreOfferedOnlyToBotsWithTheWebToolset(t *testing.T) {
	registry := application.NewToolRegistry(tools.NewWebTools(tools.WebConfig{}))

	withWeb := newWebBot(t, models.ToolWeb)
	withoutWeb := newWebBot(t, models.ToolFS)

	assert.Equal(t, []string{"web_fetch"}, webNames(registry.For(context.Background(), withWeb)))
	assert.Empty(t, registry.For(context.Background(), withoutWeb))
}

func TestWebSearchIsOfferedOnlyWhenAProviderIsConfigured(t *testing.T) {
	bot := newWebBot(t, models.ToolWeb)
	srv := webServer(t, webText(`{"results":[]}`))
	provider := newSearchProvider(t, tools.SearchConfig{Provider: tools.SearchSearXNG, BaseURL: srv.URL})

	withSearch := application.NewToolRegistry(tools.NewWebTools(tools.WebConfig{Search: provider}))
	assert.Equal(t, []string{"web_fetch", "web_search"}, webNames(withSearch.For(context.Background(), bot)))

	noSearch := application.NewToolRegistry(tools.NewWebTools(tools.WebConfig{}))
	offered := noSearch.For(context.Background(), bot)
	assert.Equal(t, []string{"web_fetch"}, webNames(offered), "zero search configuration offers no web_search")
	require.Len(t, offered, 1)
	assert.Contains(t, offered[0].Description(), "web_search is not available",
		"the tool list says that search is missing instead of failing at call time")
}

func TestWebToolSchemasAreJSONSchemaObjects(t *testing.T) {
	srv := webServer(t, webText(`{"results":[]}`))
	provider := newSearchProvider(t, tools.SearchConfig{Provider: tools.SearchSearXNG, BaseURL: srv.URL})
	registry := application.NewToolRegistry(tools.NewWebTools(tools.WebConfig{Search: provider}))

	for _, tool := range registry.For(context.Background(), newWebBot(t, models.ToolWeb)) {
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		require.NoError(t, json.Unmarshal(tool.Schema(), &schema), tool.Name())
		assert.Equal(t, "object", schema.Type, tool.Name())
		assert.NotEmpty(t, schema.Properties, tool.Name())
		for _, field := range schema.Required {
			assert.Contains(t, schema.Properties, field, "%s requires %s, which it does not declare", tool.Name(), field)
		}
		assert.NotEmpty(t, tool.Description(), tool.Name())
	}
}
