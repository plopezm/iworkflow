package di

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

func TestNewModuleWithoutWebOptionsReadsTheSavedSettings(t *testing.T) {
	module, err := NewModule(nil, t.TempDir(), nil)
	require.NoError(t, err)
	assert.NotNil(t, module)
}

func TestNewModuleRejectsAnUnknownSearchProvider(t *testing.T) {
	_, err := NewModule(nil, t.TempDir(), nil, WithSearch(tools.SearchConfig{Provider: "bing", APIKey: "k-SECRET"}))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
}

func TestNewModuleAcceptsASelfHostedSearchProvider(t *testing.T) {
	_, err := NewModule(nil, t.TempDir(), nil, WithSearch(tools.SearchConfig{Provider: tools.SearchSearXNG, BaseURL: "http://127.0.0.1:8080"}))
	require.NoError(t, err)
}
