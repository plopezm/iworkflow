package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// stubModelCatalog answers the listing of each provider id with its models, or with err.
type stubModelCatalog struct {
	ids    map[string][]string
	err    error
	called int
}

func (s *stubModelCatalog) Models(_ context.Context, provider models.Provider) ([]string, error) {
	s.called++
	if s.err != nil {
		return nil, s.err
	}
	return s.ids[provider.ID()], nil
}

func newListModelsRepo(t *testing.T) *fakeRepo {
	t.Helper()
	repo := newFakeRepo()
	openAI, err := models.NewProvider("oa", "OpenAI", models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", "")
	require.NoError(t, err)
	anthropic, err := models.NewProvider("an", "Anthropic", models.KindAnthropic, models.CredentialAPIKey, "", "k")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(context.Background(), openAI))
	require.NoError(t, repo.SaveProvider(context.Background(), anthropic))
	return repo
}

func TestListProviderModelsReturnsTheChatModelsOfTheProvider(t *testing.T) {
	repo := newListModelsRepo(t)
	catalog := &stubModelCatalog{ids: map[string][]string{"oa": {"gpt-a", "nomic-embed-text"}}}

	ids, err := application.NewListProviderModels(repo, catalog).Execute(context.Background(), "oa", false)

	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-a", "nomic-embed-text"}, ids, "chat offers every model the provider lists")
}

func TestListProviderModelsOffersEveryModelForEmbeddingsEmbedFirst(t *testing.T) {
	repo := newListModelsRepo(t)
	catalog := &stubModelCatalog{ids: map[string][]string{"oa": {"gpt-a", "text-embedding-3-small", "bge-m3", "Nomic-EMBED-text"}}}

	ids, err := application.NewListProviderModels(repo, catalog).Execute(context.Background(), "oa", true)

	require.NoError(t, err)
	assert.Equal(t, []string{"text-embedding-3-small", "Nomic-EMBED-text", "gpt-a", "bge-m3"}, ids, "every model is offered, the embedding ones first")
}

func TestListProviderModelsRefusesEmbeddingsOfAChatOnlyProvider(t *testing.T) {
	repo := newListModelsRepo(t)
	catalog := &stubModelCatalog{}

	_, err := application.NewListProviderModels(repo, catalog).Execute(context.Background(), "an", true)

	assert.ErrorIs(t, err, berrors.ErrEmbeddingsUnsupported)
	assert.Zero(t, catalog.called, "an unsupported listing never reaches the provider")
}

func TestListProviderModelsFailsForAnUnknownProvider(t *testing.T) {
	repo := newListModelsRepo(t)
	catalog := &stubModelCatalog{}

	_, err := application.NewListProviderModels(repo, catalog).Execute(context.Background(), "missing", false)

	assert.ErrorIs(t, err, berrors.ErrProviderNotFound)
}

func TestListProviderModelsShowsTheListingFailure(t *testing.T) {
	repo := newListModelsRepo(t)
	boom := errors.New("listing timed out")
	catalog := &stubModelCatalog{err: boom}

	_, err := application.NewListProviderModels(repo, catalog).Execute(context.Background(), "oa", false)

	assert.ErrorIs(t, err, boom, "the form shows why the list is missing")
}
