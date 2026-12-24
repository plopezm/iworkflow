package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// botOf returns a bot with the given id, on a provider it does not need for these tests.
func botOf(t *testing.T, id string) models.Bot {
	t.Helper()
	bot, err := models.NewBot(id, models.BotSpec{Name: id, Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: t.TempDir()})
	require.NoError(t, err)
	return bot
}

// webStore keeps the web settings in memory and records the exceptions a bot has.
type webStore struct {
	search     outbound.SearchSettings
	searchSet  bool
	exceptions map[string][]outbound.FetchException
}

func newWebStore() *webStore {
	return &webStore{exceptions: map[string][]outbound.FetchException{}}
}

func (s *webStore) GetSearchSettings(context.Context) (outbound.SearchSettings, bool, error) {
	return s.search, s.searchSet, nil
}

func (s *webStore) SaveSearchSettings(_ context.Context, settings outbound.SearchSettings) error {
	s.search, s.searchSet = settings, true
	return nil
}

func (s *webStore) DeleteSearchSettings(context.Context) error {
	s.search, s.searchSet = outbound.SearchSettings{}, false
	return nil
}

func (s *webStore) ListFetchExceptions(_ context.Context, botID string) ([]outbound.FetchException, error) {
	return append([]outbound.FetchException(nil), s.exceptions[botID]...), nil
}

func (s *webStore) AddFetchException(_ context.Context, botID string, exception outbound.FetchException) error {
	s.exceptions[botID] = append(s.exceptions[botID], exception)
	return nil
}

func (s *webStore) DeleteFetchException(_ context.Context, botID string, exception outbound.FetchException) error {
	kept := s.exceptions[botID][:0]
	for _, item := range s.exceptions[botID] {
		if item != exception {
			kept = append(kept, item)
		}
	}
	s.exceptions[botID] = kept
	return nil
}

// vetterStub refuses the hosts it is told to refuse and records every host it was asked about.
type vetterStub struct {
	refuse  map[string]bool
	checked []string
}

func (v *vetterStub) VetException(_ context.Context, host string) error {
	v.checked = append(v.checked, host)
	if v.refuse[host] {
		return berrors.ErrInvalidFetchException
	}
	return nil
}

// The key is typed once and stored; the screen shows only that one is stored, never the key.
func TestSaveWebSearchStoresTheKeyAndNeverReturnsIt(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	require.NoError(t, application.NewSaveWebSearch(store).Execute(ctx, application.WebSearchInput{
		Provider: "brave", APIKey: "BSA-secret-value",
	}))
	assert.Equal(t, "BSA-secret-value", store.search.APIKey, "the key is stored")

	view, err := application.NewGetWebSearch(store).Execute(ctx)
	require.NoError(t, err)
	assert.True(t, view.Configured)
	assert.Equal(t, "brave", view.Provider)
	assert.True(t, view.HasKey)
	assert.NotContains(t, view.BaseURL, "secret")
}

// An empty key field keeps the stored key, because the screen never shows it, so a save of the other fields keeps it.
func TestSaveWebSearchKeepsTheStoredKeyWhenNothingIsTyped(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	store.search = outbound.SearchSettings{Provider: "tavily", BaseURL: "https://api.tavily.example/v1", APIKey: "tvly-stored"}
	store.searchSet = true

	require.NoError(t, application.NewSaveWebSearch(store).Execute(ctx, application.WebSearchInput{
		Provider: "tavily", BaseURL: "https://api.tavily.example/v2",
	}), "the same host and port are the same endpoint: the key stays")
	assert.Equal(t, "tvly-stored", store.search.APIKey)
}

// A stored key goes only to the endpoint it was typed for. A changed host, or a changed provider, refuses the save while the
// key is kept, so the key is never sent to another host; the stored settings stay as they were.
func TestChangingTheEndpointOrProviderRefusesTheStoredKey(t *testing.T) {
	cases := []struct {
		name  string
		input application.WebSearchInput
	}{
		{"another host", application.WebSearchInput{Provider: "tavily", BaseURL: "https://attacker.example/v1"}},
		{"another port of the same host", application.WebSearchInput{Provider: "tavily", BaseURL: "https://api.tavily.example:8443/v1"}},
		{"another provider", application.WebSearchInput{Provider: "exa", BaseURL: "https://api.tavily.example/v1"}},
		{"no base URL where one was stored", application.WebSearchInput{Provider: "tavily"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := newWebStore()
			store.search = outbound.SearchSettings{Provider: "tavily", BaseURL: "https://api.tavily.example/v1", APIKey: "tvly-stored"}
			store.searchSet = true

			err := application.NewSaveWebSearch(store).Execute(ctx, tc.input)
			assert.ErrorIs(t, err, berrors.ErrInvalidWebSearch)
			assert.Equal(t, "https://api.tavily.example/v1", store.search.BaseURL, "nothing changed")
			assert.Equal(t, "tvly-stored", store.search.APIKey, "the stored key is still there")
		})
	}
}

// Typing a key with a new endpoint is the way to change the endpoint: the typed key goes where the user said.
func TestTypingTheKeyAgainAllowsANewEndpoint(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	store.search = outbound.SearchSettings{Provider: "tavily", BaseURL: "https://api.tavily.example/v1", APIKey: "tvly-old"}
	store.searchSet = true

	require.NoError(t, application.NewSaveWebSearch(store).Execute(ctx, application.WebSearchInput{
		Provider: "tavily", BaseURL: "https://other.example/v1", APIKey: "tvly-new",
	}))
	assert.Equal(t, "https://other.example/v1", store.search.BaseURL)
	assert.Equal(t, "tvly-new", store.search.APIKey)
}

// SearXNG needs its address and takes no key: a key typed for it is dropped, so no key is left to be sent anywhere.
func TestSearXNGNeedsAnAddressAndStoresNoKey(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	save := application.NewSaveWebSearch(store)
	assert.ErrorIs(t, save.Execute(ctx, application.WebSearchInput{Provider: "searxng"}), berrors.ErrInvalidWebSearch)
	assert.ErrorIs(t, save.Execute(ctx, application.WebSearchInput{Provider: "searxng", BaseURL: "ftp://search.example"}), berrors.ErrInvalidWebSearch)
	assert.ErrorIs(t, save.Execute(ctx, application.WebSearchInput{Provider: "google", BaseURL: "https://x.example"}), berrors.ErrInvalidWebSearch)

	require.NoError(t, save.Execute(ctx, application.WebSearchInput{Provider: "searxng", BaseURL: "http://127.0.0.1:8888", APIKey: "unused"}))
	assert.Empty(t, store.search.APIKey)
	assert.Equal(t, "http://127.0.0.1:8888", store.search.BaseURL)
}

// A hosted provider needs a key: clearing the stored one, with nothing typed, is refused.
func TestHostedProviderNeedsAKey(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	err := application.NewSaveWebSearch(store).Execute(ctx, application.WebSearchInput{Provider: "exa", ClearKey: true})
	assert.ErrorIs(t, err, berrors.ErrInvalidWebSearch)
	assert.False(t, store.searchSet)
}

// Clearing the key with SearXNG removes it and keeps the address.
func TestClearingTheKeyRemovesIt(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	store.search = outbound.SearchSettings{Provider: "brave", APIKey: "BSA-old"}
	store.searchSet = true
	require.NoError(t, application.NewSaveWebSearch(store).Execute(ctx, application.WebSearchInput{Provider: "searxng", BaseURL: "https://search.example", ClearKey: true}))
	assert.Empty(t, store.search.APIKey)
	assert.Equal(t, "https://search.example", store.search.BaseURL)
}

// Turning web search off removes the configuration; the screen then says it is not configured.
func TestDeleteWebSearchTurnsItOff(t *testing.T) {
	ctx := context.Background()
	store := newWebStore()
	store.search = outbound.SearchSettings{Provider: "brave", APIKey: "BSA"}
	store.searchSet = true
	require.NoError(t, application.NewDeleteWebSearch(store).Execute(ctx))
	assert.False(t, store.searchSet, "the configuration is removed from the store")
	view, err := application.NewGetWebSearch(store).Execute(ctx)
	require.NoError(t, err)
	assert.False(t, view.Configured)
	assert.False(t, view.HasKey)
}

// An exception is vetted before it is stored: a host that is the machine itself, or that resolves to it, is refused and
// nothing is stored. A good host is stored in its canonical form.
func TestAddFetchExceptionVetsTheHostBeforeStoringIt(t *testing.T) {
	ctx := context.Background()
	bot := botsStub{bots: map[string]models.Bot{"bot1": botOf(t, "bot1")}}
	store := newWebStore()
	vetter := &vetterStub{refuse: map[string]bool{"loopback.example": true}}
	add := application.NewAddFetchException(store, bot, vetter)

	err := add.Execute(ctx, "bot1", "loopback.example", 8080)
	assert.ErrorIs(t, err, berrors.ErrInvalidFetchException)
	assert.Empty(t, store.exceptions["bot1"], "a refused host is not stored")

	require.NoError(t, add.Execute(ctx, "bot1", "  Fileserver.LAN. ", 9000))
	assert.Equal(t, []outbound.FetchException{{Host: "fileserver.lan", Port: 9000}}, store.exceptions["bot1"])
	assert.Contains(t, vetter.checked, "fileserver.lan", "the stored host is the one that was vetted")
}

// Hosts that are not hosts, and ports out of range, are refused before the vetter is asked.
func TestAddFetchExceptionRefusesMalformedInputBeforeVetting(t *testing.T) {
	ctx := context.Background()
	bot := botsStub{bots: map[string]models.Bot{"bot1": botOf(t, "bot1")}}
	store := newWebStore()
	vetter := &vetterStub{}
	add := application.NewAddFetchException(store, bot, vetter)

	cases := []struct {
		host string
		port int
	}{
		{"", 80}, {"http://fileserver.lan", 80}, {"fileserver.lan/path", 80}, {"file server", 80},
		{"fileserver.lan:8080", 0}, {"fileserver.lan", -1}, {"fileserver.lan", 65536}, {"user@fileserver.lan", 80},
	}
	for _, tc := range cases {
		err := add.Execute(ctx, "bot1", tc.host, tc.port)
		assert.ErrorIs(t, err, berrors.ErrInvalidFetchException, "%q:%d", tc.host, tc.port)
	}
	assert.Empty(t, vetter.checked)
	assert.Empty(t, store.exceptions["bot1"])
}

// A literal address is checked as the address itself; a private one is an exception the vetter may accept.
func TestAddFetchExceptionAcceptsAPrivateLiteral(t *testing.T) {
	ctx := context.Background()
	bot := botsStub{bots: map[string]models.Bot{"bot1": botOf(t, "bot1")}}
	store := newWebStore()
	add := application.NewAddFetchException(store, bot, &vetterStub{})
	require.NoError(t, add.Execute(ctx, "bot1", "192.168.1.20", 0))
	assert.Equal(t, []outbound.FetchException{{Host: "192.168.1.20", Port: 0}}, store.exceptions["bot1"], "0 is any port")
}

func TestFetchExceptionsOfAnUnknownBotAreRefused(t *testing.T) {
	ctx := context.Background()
	bot := botsStub{bots: map[string]models.Bot{}}
	store := newWebStore()
	err := application.NewAddFetchException(store, bot, &vetterStub{}).Execute(ctx, "ghost", "fileserver.lan", 80)
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
	err = application.NewDeleteFetchException(store, bot).Execute(ctx, "ghost", "fileserver.lan", 80)
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
}

func TestDeleteFetchExceptionRemovesOnlyThatException(t *testing.T) {
	ctx := context.Background()
	bot := botsStub{bots: map[string]models.Bot{"bot1": botOf(t, "bot1")}}
	store := newWebStore()
	store.exceptions["bot1"] = []outbound.FetchException{{Host: "a.lan", Port: 80}, {Host: "b.lan", Port: 0}}
	require.NoError(t, application.NewDeleteFetchException(store, bot).Execute(ctx, "bot1", "a.lan", 80))
	assert.Equal(t, []outbound.FetchException{{Host: "b.lan", Port: 0}}, store.exceptions["bot1"])

	listed, err := application.NewListFetchExceptions(store).Execute(ctx, "bot1")
	require.NoError(t, err)
	assert.Equal(t, []outbound.FetchException{{Host: "b.lan", Port: 0}}, listed)
}
