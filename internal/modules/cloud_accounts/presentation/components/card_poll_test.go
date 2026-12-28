package components

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/presentation/state"
)

// An OAuth card morphs its client secret form and never renders a value.
func TestAnOAuthCardOffersAMorphingClientSecretForm(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, CloudAccountCard(state.Card{ID: "a1", CanClientSecret: true}).Render(context.Background(), &buf))
	assert.Contains(t, buf.String(), `hx-post="/cloud-accounts/accounts/a1/client-secret" hx-target="#cloud-account-a1" hx-swap="morph:outerHTML"`)
	assert.Contains(t, buf.String(), `<input type="password" name="client_secret"`)
}

// A pending card polls itself. While its disconnect is confirmed the poll keeps the confirmation, so a refresh never morphs it away.
func TestAPendingCardPollsWithTheConfirmationOfADisconnect(t *testing.T) {
	for confirm, poll := range map[bool]string{
		false: `data-cloud-account="a1" hx-get="/cloud-accounts/accounts/a1"`,
		true:  `data-cloud-account="a1" hx-get="/cloud-accounts/accounts/a1?confirm=disconnect"`,
	} {
		var buf bytes.Buffer
		require.NoError(t, CloudAccountCard(state.Card{ID: "a1", Pending: true, Confirm: confirm}).Render(context.Background(), &buf))
		assert.Contains(t, buf.String(), poll)
	}
}

// A pending card keeps the notice it shows across its polls, so a refresh never clears what the user just saved.
func TestAPendingCardPollKeepsItsNotice(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, CloudAccountCard(state.Card{ID: "a1", Pending: true, Notice: state.NoticeBotsSaved}).Render(context.Background(), &buf))
	assert.Contains(t, buf.String(), `hx-get="/cloud-accounts/accounts/a1?notice=bots_saved"`)
}
