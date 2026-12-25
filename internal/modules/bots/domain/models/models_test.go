package models_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestNewProvider(t *testing.T) {
	tests := []struct {
		name    string
		kind    models.ProviderKind
		baseURL string
		wantURL string
		wantErr bool
	}{
		{"openai needs a url", models.KindOpenAI, "", "", true},
		{"openai trims trailing slash", models.KindOpenAI, " http://localhost:11434/v1/ ", "http://localhost:11434/v1", false},
		{"anthropic defaults the url", models.KindAnthropic, "", models.DefaultAnthropicURL, false},
		{"rejects non http scheme", models.KindOpenAI, "ftp://host", "", true},
		{"rejects unknown kind", models.ProviderKind("x"), "https://h", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := models.NewProvider("p1", "Local", tc.kind, "", tc.baseURL, "")
			if tc.wantErr {
				require.Error(t, err)
				assert.True(t, errors.Is(err, berrors.ErrInvalidProvider))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantURL, provider.BaseURL())
		})
	}
}

func TestProviderNeverPrintsItsKey(t *testing.T) {
	provider, err := models.NewProvider("p1", "Cloud", models.KindOpenAI, "", "https://api.openai.com/v1", "sk-secret")
	require.NoError(t, err)
	assert.True(t, provider.HasSecret())
	assert.NotContains(t, provider.String(), "sk-secret")
	assert.NotContains(t, provider.LogValue().String(), "sk-secret")
	assert.True(t, provider.SupportsEmbeddings())
}

func TestProviderRequiresNameAndID(t *testing.T) {
	_, err := models.NewProvider("p1", "  ", models.KindOpenAI, "", "https://h", "")
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	_, err = models.NewProvider("", "n", models.KindOpenAI, "", "https://h", "")
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	_, err = models.NewProvider("p", strings.Repeat("a", 81), models.KindOpenAI, "", "https://h", "")
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
}

func TestNewBot(t *testing.T) {
	chat := models.ModelRef{ProviderID: "p1", Model: "gpt"}
	emb := models.ModelRef{ProviderID: "p1", Model: "embed"}
	tests := []struct {
		name      string
		botName   string
		chat      models.ModelRef
		embedding models.ModelRef
		toolsets  []models.Toolset
		wantErr   bool
	}{
		{"ok without embeddings", "Watcher", chat, models.ModelRef{}, nil, false},
		{"ok with embeddings", "Watcher", chat, emb, nil, false},
		{"name required", " ", chat, emb, nil, true},
		{"chat model required", "W", models.ModelRef{ProviderID: "p1"}, emb, nil, true},
		{"half embeddings model", "W", chat, models.ModelRef{ProviderID: "p1"}, nil, true},
		{"unknown toolset", "W", chat, emb, []models.Toolset{"shell"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := models.NewBot("b1", models.BotSpec{Name: tc.botName, SystemPrompt: "be useful", Chat: tc.chat, Embedding: tc.embedding, Workdir: "/work/bot", Toolsets: tc.toolsets})
			if tc.wantErr {
				assert.ErrorIs(t, err, berrors.ErrInvalidBot)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestBotToolsetsAreDeduplicatedSortedAndCopied(t *testing.T) {
	chat := models.ModelRef{ProviderID: "p1", Model: "m"}
	bot, err := models.NewBot("b", models.BotSpec{Name: "n", Chat: chat, Workdir: "/work/bot", Paused: true,
		Toolsets: []models.Toolset{models.ToolNotify, models.ToolMemory, models.ToolNotify}})
	require.NoError(t, err)
	assert.Equal(t, []models.Toolset{models.ToolMemory, models.ToolNotify}, bot.Toolsets())
	assert.True(t, bot.Has(models.ToolMemory))
	assert.False(t, bot.Has(models.ToolHTTP))
	assert.True(t, bot.Paused())
	bot.Toolsets()[0] = models.ToolHTTP
	assert.True(t, bot.Has(models.ToolMemory), "mutating the returned slice must not change the bot")
}

func TestProviderCredentialKindAndAuthHeader(t *testing.T) {
	tests := []struct {
		name       string
		kind       models.ProviderKind
		credential models.CredentialKind
		secret     string
		wantName   string
		wantValue  string
	}{
		{"anthropic api key", models.KindAnthropic, models.CredentialAPIKey, "k", "x-api-key", "k"},
		{"openai api key", models.KindOpenAI, models.CredentialAPIKey, "k", "Authorization", "Bearer k"},
		{"openai token", models.KindOpenAI, models.CredentialToken, "t", "Authorization", "Bearer t"},
		{"local server without secret", models.KindOpenAI, "", "", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := models.NewProvider("p", "n", tc.kind, tc.credential, "http://localhost:1/v1", tc.secret)
			require.NoError(t, err)
			name, value := provider.AuthHeader()
			assert.Equal(t, tc.wantName, name)
			assert.Equal(t, tc.wantValue, value)
		})
	}
}

func TestProviderCredentialDefaultsAndValidation(t *testing.T) {
	provider, err := models.NewProvider("p", "n", models.KindOpenAI, "", "https://h", "")
	require.NoError(t, err)
	assert.Equal(t, models.CredentialAPIKey, provider.Credential(), "an empty credential kind means an API key")

	token, err := models.NewProvider("p", "n", models.KindOpenAI, models.CredentialToken, "https://h", "sub-secret-123")
	require.NoError(t, err)
	assert.NotContains(t, token.LogValue().String(), "sub-secret-123", "a subscription token is redacted like a key")

	_, err = models.NewProvider("p", "n", models.KindOpenAI, models.CredentialKind("cookie"), "https://h", "")
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
}

func TestFileShellAndWebToolsetsAreKnownAndStoredBotsKeepWorking(t *testing.T) {
	chat := models.ModelRef{ProviderID: "p", Model: "m"}
	assert.Equal(t, models.Toolset("fs"), models.ToolFS)
	assert.Equal(t, models.Toolset("bash"), models.ToolBash)
	assert.Equal(t, models.Toolset("web"), models.ToolWeb)
	assert.Equal(t, models.Toolset("skills"), models.ToolSkills)

	legacy := []models.Toolset{models.ToolMemory, models.ToolSessionSearch, models.ToolSkillManage, models.ToolCronJobs, models.ToolNotify, models.ToolHTTP, models.ToolSkillScripts}
	assert.ElementsMatch(t, append(append([]models.Toolset(nil), legacy...), models.ToolSkills, models.ToolFS, models.ToolBash, models.ToolWeb, models.ToolIntegrations, models.ToolWorkspaces, models.ToolTasks, models.ToolKnowledge), models.Toolsets())

	bot, err := models.NewBot("b", models.BotSpec{Name: "n", Chat: chat, Workdir: "/work/bot",
		Toolsets: []models.Toolset{models.ToolWeb, models.ToolFS, models.ToolBash, models.ToolFS}})
	require.NoError(t, err)
	assert.Equal(t, []models.Toolset{models.ToolBash, models.ToolFS, models.ToolWeb}, bot.Toolsets())

	// A bot stored before the new toolsets existed keeps its toolsets and still loads.
	bot, err = models.NewBot("b", models.BotSpec{Name: "n", Chat: chat, Workdir: "/work/bot", Toolsets: legacy})
	require.NoError(t, err)
	assert.Len(t, bot.Toolsets(), len(legacy))
	for _, toolset := range legacy {
		assert.True(t, bot.Has(toolset), toolset)
	}
	assert.False(t, bot.Has(models.ToolFS))

	_, err = models.NewBot("b", models.BotSpec{Name: "n", Chat: chat, Workdir: "/work/bot", Toolsets: []models.Toolset{"shell"}})
	assert.ErrorIs(t, err, berrors.ErrInvalidBot)
}

func TestBotEffortAndWorkdir(t *testing.T) {
	chat := models.ModelRef{ProviderID: "p", Model: "m"}
	tests := []struct {
		name    string
		effort  models.Effort
		workdir string
		wantDir string
		wantErr bool
	}{
		{"no effort keeps provider default", "", "/work/a", "/work/a", false},
		{"high effort", models.EffortHigh, "/work/a", "/work/a", false},
		{"unknown effort", models.Effort("extreme"), "/work/a", "", true},
		{"workdir required", "", "  ", "", true},
		{"workdir must be absolute", "", "relative/dir", "", true},
		{"workdir is cleaned", "", "/work/a/../b/", "/work/b", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot, err := models.NewBot("b", models.BotSpec{Name: "n", Chat: chat, Effort: tc.effort, Workdir: tc.workdir})
			if tc.wantErr {
				assert.ErrorIs(t, err, berrors.ErrInvalidBot)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantDir, bot.Workdir())
			assert.Equal(t, tc.effort, bot.Effort())
		})
	}
}
