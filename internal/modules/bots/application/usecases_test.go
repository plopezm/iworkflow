package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func seededProviders(t *testing.T, repo *fakeRepo) (openai models.Provider, anthropic models.Provider) {
	t.Helper()
	ids := &sequenceIDs{}
	create := application.NewCreateProvider(repo, ids)
	var err error
	openai, err = create.Execute(context.Background(), application.ProviderInput{Name: "Local", Kind: models.KindOpenAI, BaseURL: "http://localhost:11434/v1"})
	require.NoError(t, err)
	anthropic, err = create.Execute(context.Background(), application.ProviderInput{Name: "Claude", Kind: models.KindAnthropic, Credential: models.CredentialAPIKey, Secret: "k"})
	require.NoError(t, err)
	return openai, anthropic
}

func TestCreateProviderRejectsInvalidInputWithoutStoring(t *testing.T) {
	repo := newFakeRepo()
	_, err := application.NewCreateProvider(repo, &sequenceIDs{}).Execute(context.Background(), application.ProviderInput{Name: "x", Kind: models.KindOpenAI})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Empty(t, repo.providers)
}

func TestUpdateProviderKeepsOrClearsTheKey(t *testing.T) {
	repo := newFakeRepo()
	_, claude := seededProviders(t, repo)
	update := application.NewUpdateProvider(repo, repo)
	ctx := context.Background()

	kept, err := update.Execute(ctx, claude.ID(), application.ProviderInput{Name: "Claude 2", Kind: models.KindAnthropic})
	require.NoError(t, err)
	assert.Equal(t, "k", kept.Secret(), "an empty secret keeps the stored one")
	assert.Equal(t, models.CredentialAPIKey, kept.Credential())
	assert.Equal(t, "Claude 2", repo.providers[claude.ID()].Name())

	replaced, err := update.Execute(ctx, claude.ID(), application.ProviderInput{Name: "Claude 2", Kind: models.KindAnthropic, Secret: "new"})
	require.NoError(t, err)
	assert.Equal(t, "new", replaced.Secret())

	cleared, err := update.Execute(ctx, claude.ID(), application.ProviderInput{Name: "Claude 2", Kind: models.KindAnthropic, ClearSecret: true})
	require.NoError(t, err)
	assert.False(t, cleared.HasSecret())

	_, err = update.Execute(ctx, "missing", application.ProviderInput{Name: "x", Kind: models.KindAnthropic})
	assert.ErrorIs(t, err, berrors.ErrProviderNotFound)
}

// refusingFolders refuses one directory, as the composition root refuses a directory that is or contains the data folder.
type refusingFolders struct{ refused string }

func (f refusingFolders) Check(_ context.Context, workdir string) error {
	if workdir == f.refused {
		return fmt.Errorf("%w: the data folder", berrors.ErrInvalidBot)
	}
	return nil
}

// openFolders accepts every directory.
type openFolders struct{}

func (openFolders) Check(context.Context, string) error { return nil }

// A directory the folder rule refuses is never saved: a create leaves no bot, and an update keeps the bot's directory.
func TestBotDirectoryTheRuleRefusesIsNeverSaved(t *testing.T) {
	repo := newFakeRepo()
	_, claude := seededProviders(t, repo)
	ctx := context.Background()
	chat := models.ModelRef{ProviderID: claude.ID(), Model: "c"}
	rule := refusingFolders{refused: "/work/data"}

	_, err := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, rule).Execute(ctx, application.BotInput{Name: "A", Workdir: "/work/data", Chat: chat})
	require.ErrorIs(t, err, berrors.ErrInvalidBot)
	assert.Empty(t, repo.bots)

	bot, err := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, openFolders{}).Execute(ctx, application.BotInput{Name: "B", Workdir: "/work/b", Chat: chat})
	require.NoError(t, err)
	_, err = application.NewUpdateBot(repo, repo, rule).Execute(ctx, bot.ID(), application.BotInput{Name: "B", Workdir: "/work/data", Chat: chat})
	require.ErrorIs(t, err, berrors.ErrInvalidBot)
	assert.Equal(t, "/work/b", repo.bots[bot.ID()].Workdir())
}

func TestCreateBot(t *testing.T) {
	repo := newFakeRepo()
	local, claude := seededProviders(t, repo)
	create := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, openFolders{})
	tests := []struct {
		name    string
		input   application.BotInput
		wantErr error
	}{
		{"chat and embeddings", application.BotInput{Name: "A", Workdir: "/work/a", Chat: models.ModelRef{ProviderID: claude.ID(), Model: "c"}, Embedding: models.ModelRef{ProviderID: local.ID(), Model: "e"}}, nil},
		{"unknown chat provider", application.BotInput{Name: "B", Workdir: "/work/a", Chat: models.ModelRef{ProviderID: "nope", Model: "c"}}, berrors.ErrProviderNotFound},
		{"anthropic cannot embed", application.BotInput{Name: "C", Workdir: "/work/a", Chat: models.ModelRef{ProviderID: claude.ID(), Model: "c"}, Embedding: models.ModelRef{ProviderID: claude.ID(), Model: "e"}}, berrors.ErrInvalidBot},
		{"invalid name", application.BotInput{Name: "", Workdir: "/work/a", Chat: models.ModelRef{ProviderID: claude.ID(), Model: "c"}}, berrors.ErrInvalidBot},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := len(repo.bots)
			bot, err := create.Execute(context.Background(), tc.input)
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
				assert.Len(t, repo.bots, before, "a rejected bot is not stored")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, bot, repo.bots[bot.ID()])
		})
	}
}

// A bot saved before the folder rule keeps its directory when only its other fields change, even when the rule refuses that
// directory: the rule judges a directory only when the bot sets it anew.
func TestUpdateKeepsAnUnchangedDirectoryTheRuleRefuses(t *testing.T) {
	repo := newFakeRepo()
	_, claude := seededProviders(t, repo)
	ctx := context.Background()
	chat := models.ModelRef{ProviderID: claude.ID(), Model: "c"}
	bot, err := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, openFolders{}).Execute(ctx, application.BotInput{Name: "A", Workdir: "/work/data", Chat: chat})
	require.NoError(t, err)

	updated, err := application.NewUpdateBot(repo, repo, refusingFolders{refused: "/work/data"}).Execute(ctx, bot.ID(), application.BotInput{Name: "A2", Workdir: "/work/data", Chat: chat, Paused: true})

	require.NoError(t, err)
	assert.True(t, updated.Paused())
	assert.Equal(t, "/work/data", repo.bots[bot.ID()].Workdir())
	assert.Equal(t, "A2", repo.bots[bot.ID()].Name())
}

func TestUpdateAndDeleteBot(t *testing.T) {
	repo := newFakeRepo()
	_, claude := seededProviders(t, repo)
	ctx := context.Background()
	chat := models.ModelRef{ProviderID: claude.ID(), Model: "c"}
	bot, err := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, openFolders{}).Execute(ctx, application.BotInput{Name: "A", Workdir: "/work/a", Chat: chat})
	require.NoError(t, err)

	updated, err := application.NewUpdateBot(repo, repo, openFolders{}).Execute(ctx, bot.ID(), application.BotInput{Name: "A2", Workdir: "/work/a", Chat: chat, Paused: true, Toolsets: []models.Toolset{models.ToolMemory}})
	require.NoError(t, err)
	assert.True(t, updated.Paused())
	got, err := application.NewGetBot(repo).Execute(ctx, bot.ID())
	require.NoError(t, err)
	assert.Equal(t, "A2", got.Name())

	_, err = application.NewUpdateBot(repo, repo, openFolders{}).Execute(ctx, "missing", application.BotInput{Name: "x", Workdir: "/work/a", Chat: chat})
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)

	assert.ErrorIs(t, application.NewDeleteProvider(repo).Execute(ctx, claude.ID()), berrors.ErrProviderInUse)
	require.NoError(t, application.NewDeleteBot(repo, newFakeMemoryStores(), nil, nil).Execute(ctx, bot.ID()))
	assert.ErrorIs(t, application.NewDeleteBot(repo, newFakeMemoryStores(), nil, nil).Execute(ctx, bot.ID()), berrors.ErrBotNotFound)
	assert.NoError(t, application.NewDeleteProvider(repo).Execute(ctx, claude.ID()))
}

func TestListWrapsStorageFailures(t *testing.T) {
	repo := newFakeRepo()
	boom := berrors.ErrRepository
	repo.failWith = boom
	_, err := application.NewListBots(repo).Execute(context.Background())
	assert.True(t, errors.Is(err, boom))
	_, err = application.NewListProviders(repo).Execute(context.Background())
	assert.True(t, errors.Is(err, boom))
}

func TestUpdateProviderCannotDropEmbeddingsSupportOfAnEmbeddingProvider(t *testing.T) {
	repo := newFakeRepo()
	local, claude := seededProviders(t, repo)
	ctx := context.Background()
	bot, err := application.NewCreateBot(repo, repo, &sequenceIDs{n: 100}, openFolders{}).Execute(ctx, application.BotInput{
		Name: "A", Workdir: "/work/a",
		Chat:      models.ModelRef{ProviderID: claude.ID(), Model: "c"},
		Embedding: models.ModelRef{ProviderID: local.ID(), Model: "e"},
	})
	require.NoError(t, err)
	update := application.NewUpdateProvider(repo, repo)

	_, err = update.Execute(ctx, local.ID(), application.ProviderInput{Name: "Local", Kind: models.KindAnthropic, BaseURL: "http://localhost:1"})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Equal(t, models.KindOpenAI, repo.providers[local.ID()].Kind(), "a refused update leaves the provider as stored")

	_, err = update.Execute(ctx, local.ID(), application.ProviderInput{Name: "Local 2", Kind: models.KindOpenAI, BaseURL: "http://localhost:1"})
	assert.NoError(t, err, "a change that keeps embeddings support is allowed")

	require.NoError(t, application.NewDeleteBot(repo, newFakeMemoryStores(), nil, nil).Execute(ctx, bot.ID()))
	_, err = update.Execute(ctx, local.ID(), application.ProviderInput{Name: "Local 2", Kind: models.KindAnthropic, BaseURL: "http://localhost:1"})
	assert.NoError(t, err, "with no bot using it for embeddings the kind can change")
}
