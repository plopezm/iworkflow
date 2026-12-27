package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	// completeTimeout bounds the bookkeeping that runs when a browser sign-in ends.
	completeTimeout = 30 * time.Second

	msgTimedOut     = "the sign-in timed out, connect the account again"
	msgRejected     = "the sign-in was not completed, connect the account again"
	msgKeyring      = "the system keyring is locked or unavailable, unlock it and connect again"
	msgSignInFailed = "the sign-in failed, connect the account again"
)

// StartConnect begins the browser sign-in of an OAuth or AD FS account and returns the URL the user opens. The outcome
// arrives later, in the background: the account becomes connected, or records a safe last error.
type StartConnect struct {
	store  outbound.AccountStore
	vault  outbound.SecretVault
	tokens *TokenBook
	oauth  outbound.OAuthClient
}

// NewStartConnect builds the use case.
func NewStartConnect(store outbound.AccountStore, vault outbound.SecretVault, tokens *TokenBook, oauth outbound.OAuthClient) *StartConnect {
	return &StartConnect{store: store, vault: vault, tokens: tokens, oauth: oauth}
}

// Execute returns the authorization URL. It fails with errors.ErrWrongAuth for password accounts.
func (s *StartConnect) Execute(ctx context.Context, accountID string) (string, error) {
	account, err := s.store.Get(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("read account: %w", err)
	}
	if account.Auth() == models.AuthPassword {
		return "", cerrors.ErrWrongAuth
	}
	secret, err := clientSecret(ctx, s.vault, accountID)
	if err != nil {
		return "", fmt.Errorf("read client secret: %w", err)
	}
	authURL, err := s.oauth.Authorize(ctx, account, secret, func(tokens models.TokenSet, signInErr error) {
		bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), completeTimeout)
		defer cancel()
		s.complete(bounded, accountID, tokens, signInErr)
	})
	if err != nil {
		return "", fmt.Errorf("start sign-in: %w", err)
	}
	return authURL, nil
}

// complete runs in the OAuth adapter's goroutine. A sign-in that finishes after its account was deleted leaves no
// secret behind.
func (s *StartConnect) complete(ctx context.Context, accountID string, tokens models.TokenSet, signInErr error) {
	if signInErr != nil {
		s.recordFailure(ctx, accountID, signInErr)
		return
	}
	if err := s.tokens.Save(ctx, accountID, tokens); err != nil {
		s.recordFailure(ctx, accountID, err)
		return
	}
	err := s.store.SetConnection(ctx, accountID, true, "")
	if errors.Is(err, cerrors.ErrAccountNotFound) {
		s.tokens.Forget(accountID)
		_ = s.vault.DeleteAccount(ctx, accountID)
	}
}

// recordFailure records the safe message of a failed sign-in. A failed sign-in never touches the stored tokens, so an
// account that is already connected stays connected; only a never-connected account stays disconnected. An account that
// no longer exists records nothing.
func (s *StartConnect) recordFailure(ctx context.Context, accountID string, signInErr error) {
	account, err := s.store.Get(ctx, accountID)
	if err != nil {
		return
	}
	_ = s.store.SetConnection(ctx, accountID, account.Connected(), safeSignInMessage(signInErr))
}

// safeSignInMessage maps a failure to a fixed message: it never carries a token, a code or a provider body.
func safeSignInMessage(err error) string {
	switch {
	case errors.Is(err, cerrors.ErrOAuthTimeout):
		return msgTimedOut
	case errors.Is(err, cerrors.ErrOAuthRejected):
		return msgRejected
	case errors.Is(err, cerrors.ErrKeyringUnavailable):
		return msgKeyring
	default:
		return msgSignInFailed
	}
}
