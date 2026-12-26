package outbound

import (
	"context"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// CompleteFunc receives the outcome of one browser sign-in: a token set, or a safe error. It is not called when the
// flow is cancelled (a newer flow for the same account, or the client is closed).
type CompleteFunc func(tokens models.TokenSet, err error)

// OAuthClient runs the provider sign-in and token refresh of OAuth and AD FS accounts.
type OAuthClient interface {
	// Authorize starts a browser sign-in for the account and returns the URL to open in the user's browser. The flow
	// lives in the background, bounded by a timeout, and reports its outcome to complete exactly once. A new flow for
	// the same account cancels the previous one.
	Authorize(ctx context.Context, account models.Account, clientSecret string, complete CompleteFunc) (string, error)
	// Refresh exchanges a refresh token for a new access token. It fails with errors.ErrUnauthorized when the provider
	// refuses the refresh token.
	Refresh(ctx context.Context, account models.Account, clientSecret string, refreshToken string) (models.TokenSet, error)
}
