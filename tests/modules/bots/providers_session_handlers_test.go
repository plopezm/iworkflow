package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

// claudeCodeProviderID stores a claude-code provider of the fixture and returns its id.
func claudeCodeProviderID(t *testing.T, f providerFixture) string {
	t.Helper()
	login, err := models.NewProvider("sess-1", "Session handler", models.KindClaudeCode, "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(context.Background(), login))
	return login.ID()
}

// The session endpoints answer the body of the session, never the whole screen, with status 200 (the package contract).
func TestSessionEndpointAnswersTheBodyOfTheSession(t *testing.T) {
	f := newProviderFixture(t)
	id := claudeCodeProviderID(t, f)

	rec := f.do(t, http.MethodGet, state.ProviderSessionPath(id), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "Signed in", "the fake CLI is signed in")
	assert.NotContains(t, body, "data-provider-session", "the answer is the body: the listener stays on the page")
	assert.NotContains(t, body, "Model providers", "the answer is not the whole screen")
}

// A code the CLI does not take is refused as a failure; the code the user typed is never sent back.
func TestSessionCodeIsRefusedWithoutEchoingTheCode(t *testing.T) {
	f := newProviderFixture(t)
	id := claudeCodeProviderID(t, f)

	rec := f.do(t, http.MethodPost, state.ProviderSessionCodePath(id), url.Values{"code": {"SECRET-CODE-42"}})
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "Sign-in failed or timed out", "the refusal is shown as the failed state")
	assert.Contains(t, body, "not waiting for a code", "the reason is shown")
	assert.False(t, strings.Contains(body, "SECRET-CODE-42"), "the typed code is never rendered back")
}

// Cancel with nothing running and sign-in on a signed-in CLI both answer the session, not an error.
func TestSessionCancelAndLoginAnswerTheSession(t *testing.T) {
	f := newProviderFixture(t)
	id := claudeCodeProviderID(t, f)

	rec := f.do(t, http.MethodPost, state.ProviderSessionCancelPath(id), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Signed in")

	rec = f.do(t, http.MethodPost, state.ProviderSessionLoginPath(id), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Signed in", "a signed-in CLI starts nothing and says so")
}

// A session of a provider of another kind is refused, and so is an unknown one.
func TestSessionEndpointsRefuseAnotherKindAndUnknownProviders(t *testing.T) {
	f := newProviderFixture(t)
	openai, err := models.NewProvider("api-1", "Api", models.KindOpenAI, models.CredentialAPIKey, "http://127.0.0.1:1/v1", "")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(context.Background(), openai))

	rec := f.do(t, http.MethodPost, state.ProviderSessionLoginPath("api-1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "does not sign in through a CLI", "the refusal is shown with its reason")
	assert.NotContains(t, rec.Body.String(), "Signed in", "a refused provider never reads as signed in")

	rec = f.do(t, http.MethodGet, state.ProviderSessionPath("missing"), nil)
	assert.Contains(t, rec.Body.String(), "provider not found")
}
