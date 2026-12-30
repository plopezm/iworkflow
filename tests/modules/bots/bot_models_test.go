package bots_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// switchListing answers the models each provider offers: ids by provider id, or err for every provider when it is set.
type switchListing struct {
	ids map[string][]string
	err error
}

// Models answers the listing a test set.
func (s *switchListing) Models(_ context.Context, provider models.Provider) ([]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.ids[provider.ID()], nil
}

// The list endpoint answers the model select of one field, with the models of the provider it names and the stored model kept.
// An unknown role is refused, and a failed listing is shown in the field.

func TestBotModelsEndpointOffersTheListedModelsAndKeepsTheStoredOne(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.listing.ids = map[string][]string{"p1": {"llama3", "qwen"}}

	rec := env.do(t, http.MethodGet, "/bots/models?key=b1&role=chat&chat_provider=p1&chat_model=kept", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `<option value="llama3">`)
	assert.Contains(t, body, `<option value="qwen">`)
	assert.Contains(t, body, `<option value="kept" selected>`, "the model the form had stays selected")
	assert.Contains(t, body, `id="bot-chat-model-`, "the answer is the field, so the provider change morphs it")
}

func TestBotModelsEndpointShowsTheListingFailureAndKeepsTheStoredModel(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.listing.err = errors.New("the provider did not answer")

	rec := env.do(t, http.MethodGet, "/bots/models?key=b1&role=chat&chat_provider=p1&chat_model=kept", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "the provider did not answer", "the form says why the list is missing")
	assert.Contains(t, rec.Body.String(), `<option value="kept" selected>`)
}

func TestBotModelsEndpointRefusesAnUnknownRole(t *testing.T) {
	env := newScreenEnv(t, nil)

	rec := env.do(t, http.MethodGet, "/bots/models?key=b1&role=vision", nil)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestBotModelsEndpointAsksNoEmbeddingModelWithoutAProvider(t *testing.T) {
	env := newScreenEnv(t, nil)

	rec := env.do(t, http.MethodGet, "/bots/models?key=b1&role=embedding&embedding_provider=&embedding_model=", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "<select", "with Ninguno there is no embeddings model to choose")
}

func TestNewBotEditorOffersOnlyEmbeddingProvidersAndNone(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	require.NoError(t, env.repo.SaveProvider(context.Background(), mustAnthropic(t, "p2", "Claude Sub")))

	rec := env.do(t, http.MethodGet, "/bots/editor", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	start := strings.Index(body, `name="embedding_provider"`)
	require.NotEqual(t, -1, start, "the editor has the embeddings provider select")
	select_ := body[start : start+strings.Index(body[start:], "</select>")]
	assert.Contains(t, select_, `<option value="p1">`, "an OpenAI-compatible provider serves embeddings")
	assert.NotContains(t, select_, `value="p2"`, "a chat-only provider is not offered for embeddings")
}

// mustAnthropic is a chat-only provider: Anthropic serves no embeddings.
func mustAnthropic(t *testing.T, id string, name string) models.Provider {
	t.Helper()
	provider, err := models.NewProvider(id, name, models.KindAnthropic, models.CredentialAPIKey, "", "key")
	require.NoError(t, err)
	return provider
}

// A failed listing is retried from its field: once the provider answers, the same request shows its list, with no other step.
func TestBotModelsRetryAfterAFailedListingShowsTheList(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.listing.err = errors.New("the provider did not answer")
	const request = "/bots/models?key=b1&role=chat&chat_provider=p1&chat_model=kept"

	failed := env.do(t, http.MethodGet, request, nil)

	require.Equal(t, http.StatusOK, failed.Code)
	assert.Contains(t, failed.Body.String(), "data-bot-retry", "the failure offers a retry")
	assert.Contains(t, failed.Body.String(), `hx-get="/bots/models?`, "the retry asks the same list again")

	env.listing.err = nil
	env.listing.ids = map[string][]string{"p1": {"llama3"}}
	retried := env.do(t, http.MethodGet, request, nil)

	require.Equal(t, http.StatusOK, retried.Code)
	assert.Contains(t, retried.Body.String(), `<option value="llama3">`, "the retry shows the list the provider now gives")
	assert.NotContains(t, retried.Body.String(), "data-bot-retry")
}

// A refused save shows the editor again, and its chat model field asks its provider's list again: the list reloads after a save,
// so the form never keeps a list it did not ask for.
func TestRefusedBotSaveAsksTheModelListAgain(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.listing.ids = map[string][]string{"p1": {"llama3"}}

	rec := env.do(t, http.MethodPost, "/bots/save", url.Values{
		"name": {""}, "chat_provider": {"p1"}, "chat_model": {"llama3"}, "workdir": {t.TempDir()},
	})

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	start := strings.Index(body, `data-bot-model="chat"`)
	require.NotEqual(t, -1, start, "the refused editor shows its chat model field")
	end := strings.Index(body[start:], ">")
	require.NotEqual(t, -1, end)
	field := body[start : start+end]
	assert.Contains(t, field, `hx-trigger="load"`, "the field asks its list once the editor is shown")
	assert.Contains(t, field, `hx-get="/bots/models?`, "the list is asked of the provider the form holds")
	assert.Contains(t, field, `hx-swap="morph:outerHTML"`, "the list morphs into its field")
}
