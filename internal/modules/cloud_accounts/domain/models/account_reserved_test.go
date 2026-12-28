package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// An account's alias is the id of its bot integration, so it may not take a name the bots already use: the built-in
// integrations (github, gitlab, jira) or the MCP server namespace (mcp_).
func TestNewAccountRefusesAliasesThatCollideWithBotIntegrations(t *testing.T) {
	settings := models.Settings{ClientID: "client"}
	for _, alias := range []string{"github", "gitlab", "jira", "mcp_docs", "mcp_"} {
		_, err := models.NewAccount("id-1", alias, models.KindGoogle, models.AuthOAuth, settings)
		require.ErrorIs(t, err, cerrors.ErrInvalidAccount, alias)
	}
}

func TestNewAccountKeepsAliasesThatOnlyResembleAReservedName(t *testing.T) {
	settings := models.Settings{ClientID: "client"}
	for _, alias := range []string{"gmail_work", "jira_ops", "githubby", "mail"} {
		account, err := models.NewAccount("id-1", alias, models.KindGoogle, models.AuthOAuth, settings)
		require.NoError(t, err, alias)
		assert.Equal(t, alias, account.Alias())
	}
}
