package api_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// TestRetiredAnthropicTokenIsRefusedBeforeAnyRequest: a stored Anthropic subscription token is readable, but the chat
// adapter refuses it without calling the provider. The token is never sent as a bearer.
func TestRetiredAnthropicTokenIsRefusedBeforeAnyRequest(t *testing.T) {
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, anthropicAnswerJSON)
	})
	legacy, err := models.RestoreProvider("p", "Claude", models.KindAnthropic, models.CredentialToken, server.URL, "sub-secret-123")
	require.NoError(t, err)
	chat := api.NewChatModels(fakeProviders{"p": legacy}, api.NewTransport(&http.Client{Timeout: 5 * time.Second}, nil))

	_, err = chat.For(context.Background(), models.ModelRef{ProviderID: "p", Model: "claude-test"})

	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Contains(t, err.Error(), "claude-code", "the error tells the user what to do")
	assert.NotContains(t, err.Error(), "sub-secret-123")
	assert.Zero(t, hits.Load(), "no request leaves for a retired token")
}

const anthropicAnswerJSON = `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`
