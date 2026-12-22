package di

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The module registers the providers tab at its path, and its title and page render.
func TestModuleTabsRegisterTheProvidersPage(t *testing.T) {
	module, err := NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)

	tabs := module.Tabs()
	require.Len(t, tabs, 1)
	tab := tabs[0]
	assert.Equal(t, "bots-providers", tab.Name)
	assert.Equal(t, state.ProvidersPath, tab.Pattern)

	ctx := context.Background()
	assert.NotEmpty(t, tab.Title(ctx, dock.Params{}), "the tab has a title")
	var page bytes.Buffer
	require.NoError(t, tab.Render(ctx, dock.Params{}).Render(ctx, &page))
	assert.Contains(t, page.String(), "data-bots-providers", "the tab renders the providers screen")
}

// Routes mounts the provider endpoints on the router the app passes in: the editor answers, a save answers with the screen,
// and a delete of an unknown provider says so.
func TestModuleRoutesMountTheProviderEndpoints(t *testing.T) {
	module, err := NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	r := chi.NewRouter()
	module.Routes(r)

	editor := httptest.NewRecorder()
	r.ServeHTTP(editor, httptest.NewRequest(http.MethodGet, state.ProviderEditorURL(""), nil))
	require.Equal(t, http.StatusOK, editor.Code)
	assert.Contains(t, editor.Body.String(), "data-provider-editor")

	save := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, state.ProviderSavePath, strings.NewReader(url.Values{"name": {""}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(save, req)
	require.Equal(t, http.StatusOK, save.Code)
	assert.Contains(t, save.Body.String(), "the name is required", "a refused save is answered in the screen")

	deleted := httptest.NewRecorder()
	r.ServeHTTP(deleted, httptest.NewRequest(http.MethodPost, state.ProviderDeletePath("nope"), nil))
	require.Equal(t, http.StatusOK, deleted.Code)
	assert.Contains(t, deleted.Body.String(), "provider not found")
}
