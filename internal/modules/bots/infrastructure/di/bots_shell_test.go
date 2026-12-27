package di

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Every bots screen is one shell: the global section row, or a bot's header and tab row, with the panel open. The
// navigation endpoints answer that whole shell, so the morph replaces the shell and keeps its row and header.

// shellRouter mounts the module's endpoints on a router, as the app does.
func shellRouter(t *testing.T) *chi.Mux {
	t.Helper()
	module, err := NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	r := chi.NewRouter()
	module.Routes(r)
	return r
}

func TestSectionEndpointsAnswerTheShellWithTheSectionOpen(t *testing.T) {
	r := shellRouter(t)
	markers := map[state.Section]string{
		state.SectionBots:        "data-bots-list",
		state.SectionProviders:   "data-bots-providers",
		state.SectionPermissions: "data-bots-permissions",
		state.SectionWeb:         "data-bots-web",
	}
	for _, section := range state.SectionOrder() {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, state.SectionPath(section), nil))
		require.Equal(t, http.StatusOK, rec.Code, "the section %s answers", section)
		body := rec.Body.String()
		assert.Contains(t, body, "data-bots-shell", "the section %s answers the whole shell", section)
		assert.Contains(t, body, "data-bots-section-row", "the section %s carries the section row", section)
		assert.Contains(t, body, markers[section], "the section %s shows its panel", section)
	}
}

func TestSectionEndpointRefusesAnUnknownSection(t *testing.T) {
	rec := httptest.NewRecorder()
	shellRouter(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bots/section/nope", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestBotTabEndpointsAnswerTheShellWithThePanelOpen(t *testing.T) {
	r := shellRouter(t)
	markers := map[state.BotTab][]string{
		state.BotTabChat:        {"data-bot-chat"},
		state.BotTabKnowledge:   {"data-bot-memory", "data-bot-skills"},
		state.BotTabAutomations: {"data-bot-schedules"},
		state.BotTabConnections: {"data-bot-mcp"},
		state.BotTabHistory:     {"data-bot-changes"},
		state.BotTabSettings:    {"data-bot-detail"},
	}
	for _, tab := range state.BotTabOrder() {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, state.BotTabURL("b1", tab), nil))
		require.Equal(t, http.StatusOK, rec.Code, "the tab %s answers", tab)
		body := rec.Body.String()
		assert.Contains(t, body, "data-bots-shell", "the tab %s answers the whole shell", tab)
		assert.Contains(t, body, "data-bot-tabs", "the tab %s carries the tab row", tab)
		for _, marker := range markers[tab] {
			assert.True(t, strings.Contains(body, marker), "the tab %s shows %s", tab, marker)
		}
	}
}

func TestBotTabEndpointRefusesAnUnknownTab(t *testing.T) {
	rec := httptest.NewRecorder()
	shellRouter(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bots/bot/b1/tab/nope", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
