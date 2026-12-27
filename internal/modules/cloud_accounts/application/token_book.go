package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	// tokenSkew refreshes an access token this long before it expires.
	tokenSkew = time.Minute
	// refreshTimeout bounds one refresh, however many callers wait for it.
	refreshTimeout = 45 * time.Second
	// msgRefused is stored as the account's last error when the provider refuses the refresh token.
	msgRefused = "the provider refused the sign-in, connect the account again"
)

// TokenBook is the only path to the OAuth tokens of the accounts. It keeps them in the vault, caches them per account
// and refreshes an expired access token once per account however many requests wait for it. It persists a rotated
// refresh token before any caller uses the new access token.
type TokenBook struct {
	store      outbound.AccountStore
	vault      outbound.SecretVault
	oauth      outbound.OAuthClient
	now        Clock
	mu         sync.Mutex
	cache      map[string]models.TokenSet
	refreshing map[string]*refreshCall
	locks      map[string]*sync.Mutex
}

type refreshCall struct {
	done   chan struct{}
	tokens models.TokenSet
	err    error
}

// storedToken is the JSON form of a token set inside the vault. It never leaves this package.
type storedToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// NewTokenBook builds the token book over the store, the vault and the OAuth client.
func NewTokenBook(store outbound.AccountStore, vault outbound.SecretVault, oauth outbound.OAuthClient, now Clock) *TokenBook {
	return &TokenBook{
		store: store, vault: vault, oauth: oauth, now: now,
		cache: make(map[string]models.TokenSet), refreshing: make(map[string]*refreshCall), locks: make(map[string]*sync.Mutex),
	}
}

// secretLock returns the lock of one account's secrets. A write of a token or a password and the deletion of the account
// take it, so a write never lands after the deletion that removed the account's secrets. There is one lock per account the
// process has seen; an installation has few accounts, so they are not reclaimed.
func (b *TokenBook) secretLock(accountID string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	lock, ok := b.locks[accountID]
	if !ok {
		lock = &sync.Mutex{}
		b.locks[accountID] = lock
	}
	return lock
}

// Save stores a token set in the vault and in the cache. The vault is the source of truth. An account that no longer
// exists gets nothing stored: a refresh or a sign-in that finishes after the deletion of its account leaves no token.
func (b *TokenBook) Save(ctx context.Context, accountID string, tokens models.TokenSet) error {
	lock := b.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	if _, err := b.store.Get(ctx, accountID); err != nil {
		return fmt.Errorf("account of the tokens: %w", err)
	}
	raw, err := json.Marshal(storedToken{AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken, ExpiresAt: tokens.ExpiresAt})
	if err != nil {
		return fmt.Errorf("%w: encode the token set", cerrors.ErrInvalidAccount)
	}
	if err := b.vault.Put(ctx, accountID, outbound.SecretToken, string(raw)); err != nil {
		return fmt.Errorf("store token: %w", err)
	}
	b.mu.Lock()
	b.cache[accountID] = tokens
	b.mu.Unlock()
	return nil
}

// Forget drops the cached tokens of an account. It does not touch the vault.
func (b *TokenBook) Forget(accountID string) {
	b.mu.Lock()
	delete(b.cache, accountID)
	b.mu.Unlock()
}

// Load returns the token set of an account, or errors.ErrNotConnected when the vault has none.
func (b *TokenBook) Load(ctx context.Context, accountID string) (models.TokenSet, error) {
	b.mu.Lock()
	cached, ok := b.cache[accountID]
	b.mu.Unlock()
	if ok {
		return cached, nil
	}
	// The read and the cache write hold the account's lock, so a deletion that runs meanwhile is never undone by this cache.
	lock := b.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	raw, err := b.vault.Get(ctx, accountID, outbound.SecretToken)
	if errors.Is(err, cerrors.ErrSecretNotFound) {
		return models.TokenSet{}, cerrors.ErrNotConnected
	}
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("decode stored token: %w", err)
	}
	var stored storedToken
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return models.TokenSet{}, fmt.Errorf("%w: the stored token is unreadable", cerrors.ErrNotConnected)
	}
	tokens := models.TokenSet{AccessToken: stored.AccessToken, RefreshToken: stored.RefreshToken, ExpiresAt: stored.ExpiresAt}
	b.mu.Lock()
	b.cache[accountID] = tokens
	b.mu.Unlock()
	return tokens, nil
}

// AccessToken returns a usable access token for the account, refreshing it first when it is about to expire.
// It returns errors.ErrUnauthorized when the provider refuses the refresh token; the account is then marked
// disconnected.
func (b *TokenBook) AccessToken(ctx context.Context, account models.Account) (string, error) {
	tokens, err := b.Load(ctx, account.ID())
	if err != nil {
		return "", fmt.Errorf("load tokens: %w", err)
	}
	now := b.now()
	if tokens.Valid(now, tokenSkew) {
		return tokens.AccessToken, nil
	}
	refreshed, err := b.refreshOnce(ctx, account, tokens.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh tokens: %w", err)
	}
	return refreshed.AccessToken, nil
}

func (b *TokenBook) refreshOnce(ctx context.Context, account models.Account, refreshToken string) (models.TokenSet, error) {
	id := account.ID()
	b.mu.Lock()
	if current, ok := b.cache[id]; ok && current.Valid(b.now(), tokenSkew) {
		// Another caller refreshed while this one was loading: use its result, do not refresh twice.
		b.mu.Unlock()
		return current, nil
	}
	if call, busy := b.refreshing[id]; busy {
		b.mu.Unlock()
		return waitRefresh(ctx, call)
	}
	call := &refreshCall{done: make(chan struct{})}
	b.refreshing[id] = call
	b.mu.Unlock()

	tokens, err := b.refresh(ctx, account, refreshToken)

	b.mu.Lock()
	delete(b.refreshing, id)
	call.tokens, call.err = tokens, err
	close(call.done)
	b.mu.Unlock()
	return tokens, wrapIfErr("refresh", err)
}

func waitRefresh(ctx context.Context, call *refreshCall) (models.TokenSet, error) {
	select {
	case <-call.done:
		return call.tokens, call.err
	case <-ctx.Done():
		return models.TokenSet{}, fmt.Errorf("waiting for the token refresh: %w", ctx.Err())
	}
}

// refresh runs in the caller's goroutine. It is detached from the caller's cancellation so one cancelled request does
// not fail the refresh the other callers wait for, and it is bounded by refreshTimeout.
func (b *TokenBook) refresh(ctx context.Context, account models.Account, refreshToken string) (models.TokenSet, error) {
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	secret, err := clientSecret(bounded, b.vault, account.ID())
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("read client secret: %w", err)
	}
	fresh, err := b.oauth.Refresh(bounded, account, secret, refreshToken)
	if errors.Is(err, cerrors.ErrUnauthorized) {
		b.Forget(account.ID())
		b.markRefused(bounded, account.ID())
		return models.TokenSet{}, cerrors.ErrUnauthorized
	}
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("refresh request: %w", err)
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = refreshToken
	}
	if err := b.Save(bounded, account.ID(), fresh); err != nil {
		return models.TokenSet{}, fmt.Errorf("store refreshed token: %w", err)
	}
	return fresh, nil
}

func (b *TokenBook) markRefused(ctx context.Context, accountID string) {
	// Best effort: the refusal is already reported to the caller, and the account may have been deleted meanwhile.
	_ = b.store.SetConnection(ctx, accountID, false, msgRefused)
}

// clientSecret returns the OAuth application secret of an account, or "" when the provider needs none.
func clientSecret(ctx context.Context, vault outbound.SecretVault, accountID string) (string, error) {
	secret, err := vault.Get(ctx, accountID, outbound.SecretClientSecret)
	if errors.Is(err, cerrors.ErrSecretNotFound) {
		return "", nil
	}
	return secret, wrapIfErr("read client secret", err)
}

// wrapIfErr adds context to a non-nil error and keeps nil nil.
func wrapIfErr(context string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", context, err)
}
