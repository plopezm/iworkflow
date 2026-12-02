package preferences_test

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/preferences/domain/models"
)

const agentModePromptPath = "/preferences/agent-mode/prompt"

// The dialog is HTML-escaped by templ; the assertions compare the visible text.
func visibleText(body string) string {
	return html.UnescapeString(body)
}

func TestAgentModePromptStaysHiddenUntilTheLanguageIsChosen(t *testing.T) {
	s := newSettings(t, newTestToken(t))

	rec := serve(t, s.router, http.MethodGet, agentModePromptPath, nil, nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())
}

func TestAgentModePromptAsksWhenTheLanguageIsChosenAndNoModeIsStored(t *testing.T) {
	s := newSettings(t, newTestToken(t))

	rec := s.send(t, http.MethodGet, agentModePromptPath, nil)

	require.Equal(t, http.StatusOK, rec.Code)
	body := visibleText(rec.Body.String())
	require.Contains(t, body, `id="agent-mode-prompt"`)
	require.Contains(t, body, `role="dialog"`)
	require.Contains(t, body, `hx-post="/preferences/agent-mode/prompt"`)
	require.Contains(t, body, `"mode":"chat"`)
	require.Contains(t, body, `"mode":"terminal"`)
	require.Equal(t, 2, strings.Count(body, `<button type="button"`), "one button per mode")
	require.Equal(t, 2, strings.Count(body, `aria-hidden="true"`), "one miniature per mode")
	require.Contains(t, body, "Chat")
	require.Contains(t, body, "Terminal")
	require.Contains(t, body, "lo más cómodo en el móvil")
	require.Contains(t, body, "Puedes cambiarlo más adelante en Configuración > General > Terminal.")
}

func TestAgentModePromptIsEmptyOnceAModeIsStored(t *testing.T) {
	s := newSettings(t, newTestToken(t))
	_, err := s.module.SaveDefaultAgentMode.Execute(context.Background(), "chat")
	require.NoError(t, err)

	rec := s.send(t, http.MethodGet, agentModePromptPath, nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())
}

func TestAgentModePromptPostStoresTheChoiceAndSetsNoBrowserState(t *testing.T) {
	s := newSettings(t, newTestToken(t))

	rec := s.send(t, http.MethodPost, agentModePromptPath, url.Values{"mode": {"terminal"}})

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "an empty body removes the dialog")
	require.Empty(t, rec.Header().Values("Set-Cookie"), "the choice lives in SQLite only")
	mode, err := s.module.GetDefaultAgentMode.Execute(context.Background())
	require.NoError(t, err)
	require.Equal(t, models.DefaultAgentModeTerminal, mode)
	chosen, err := s.module.IsDefaultAgentModeChosen.Execute(context.Background())
	require.NoError(t, err)
	require.True(t, chosen)

	again := s.send(t, http.MethodGet, agentModePromptPath, nil)
	require.Empty(t, again.Body.String(), "a chosen mode is never asked again")
}

func TestAgentModePromptPostRefusesAnUnknownModeAndStoresNothing(t *testing.T) {
	s := newSettings(t, newTestToken(t))

	rec := s.send(t, http.MethodPost, agentModePromptPath, url.Values{"mode": {"tui"}})

	require.Equal(t, http.StatusOK, rec.Code)
	body := visibleText(rec.Body.String())
	require.Contains(t, body, `id="agent-mode-prompt"`, "the dialog is shown again with the error")
	require.Contains(t, body, "modo de agente no válido")
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	chosen, err := s.module.IsDefaultAgentModeChosen.Execute(context.Background())
	require.NoError(t, err)
	require.False(t, chosen, "nothing is stored for an unknown mode")
}

func TestAgentModePromptStaysHiddenWhenTheStoredModeCannotBeRead(t *testing.T) {
	s := newSettings(t, newTestToken(t))
	_, err := s.db.ExecContext(context.Background(), "DROP TABLE app_preferences")
	require.NoError(t, err)

	rec := s.send(t, http.MethodGet, agentModePromptPath, nil)

	// A read failure must not re-ask a user who may have chosen already: asking again could overwrite it.
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())
}

func TestAgentModePromptPostKeepsAModeStoredMeanwhile(t *testing.T) {
	s := newSettings(t, newTestToken(t))
	// The user picked Terminal in Settings while an old dialog was still open in another tab.
	rec := s.send(t, http.MethodPost, "/preferences/agent-mode", url.Values{"mode": {"terminal"}})
	require.Equal(t, http.StatusOK, rec.Code)

	rec = s.send(t, http.MethodPost, agentModePromptPath, url.Values{"mode": {"chat"}})

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String(), "the stale dialog just closes")
	mode, err := s.module.GetDefaultAgentMode.Execute(context.Background())
	require.NoError(t, err)
	require.Equal(t, models.DefaultAgentModeTerminal, mode, "the stored choice must not be overwritten")
}

func TestAgentModePromptPostStoresNothingWhenTheStoredModeCannotBeRead(t *testing.T) {
	s := newSettings(t, newTestToken(t))
	_, err := s.db.ExecContext(context.Background(), "DROP TABLE app_preferences")
	require.NoError(t, err)

	rec := s.send(t, http.MethodPost, agentModePromptPath, url.Values{"mode": {"terminal"}})

	// Failing closed, as the GET does: the dialog just closes and no save is attempted, so a stored mode that
	// could not be read cannot be overwritten.
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())
}
