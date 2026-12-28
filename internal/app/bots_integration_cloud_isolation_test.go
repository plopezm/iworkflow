package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	cloudmodels "iworkflow/internal/modules/cloud_accounts/domain/models"
)

// A failing account does not hide the other accounts of the bot: it is listed as not configured, with its cause.
func TestAFailingAccountDoesNotHideTheOtherAccounts(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t), exchangeAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	source := cloudBotSource{
		access: fixture.access(),
		build: func(account cloudmodels.Account, access cloudAccess) (*cloudIntegration, error) {
			if account.Alias() == "exchange_pwd" {
				return nil, errors.New("boom")
			}
			return newCloudIntegration(account, access)
		},
	}

	listed, err := source.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, "gmail_work", listed[0].ID())
	assert.Len(t, listed[0].Actions(), 7)

	assert.Equal(t, "exchange_pwd", listed[1].ID())
	configured, err := listed[1].Configured(context.Background())
	require.Error(t, err)
	assert.False(t, configured)
	assert.Contains(t, err.Error(), "boom")
	assert.Empty(t, listed[1].Actions())
}

// A failing account's id still resolves, so the call reports its cause instead of "unknown".
func TestAFailingAccountNarrowedByItsAliasReportsItsCause(t *testing.T) {
	fixture := &cloudFixture{accounts: []cloudmodels.Account{exchangeAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	source := cloudBotSource{
		access: fixture.access(),
		build: func(cloudmodels.Account, cloudAccess) (*cloudIntegration, error) {
			return nil, errors.New("boom")
		},
	}

	listed, err := source.IntegrationsOf(context.Background(), "bot-1", "exchange_pwd")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	_, err = listed[0].Configured(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

// A failing cloud source (the bot's accounts cannot be read) does not hide the other sources of the bot.
func TestAFailingCloudSourceKeepsTheOtherSourcesOfTheBot(t *testing.T) {
	failing := cloudBotSource{access: cloudAccess{
		listForBot: func(context.Context, string) ([]cloudmodels.Account, error) {
			return nil, errors.New("database is locked")
		},
	}}
	healthyFixture := &cloudFixture{accounts: []cloudmodels.Account{gmailAccount(t)}, mail: &fakeCloudMail{}, files: &fakeCloudFiles{}}
	composite := application.NewBotSources(failing, cloudBotSource{access: healthyFixture.access()})

	listed, err := composite.IntegrationsOf(context.Background(), "bot-1", "")
	require.NoError(t, err)
	require.Len(t, listed, 2)
	_, err = listed[0].Configured(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "database is locked")
	assert.Equal(t, "gmail_work", listed[1].ID())
	configured, err := listed[1].Configured(context.Background())
	require.NoError(t, err)
	assert.True(t, configured)
}
