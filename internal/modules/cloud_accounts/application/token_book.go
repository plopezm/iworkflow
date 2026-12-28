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
//
// Every save starts a new token generation of the account. A refresh remembers the generation of the tokens it started
// from and discards its outcome when a newer save happened meanwhile: a sign-in that completes during a refresh keeps
// its own tokens, and the caller gets the current token.
type TokenBook struct {
	store       outbound.AccountStore
	vault       outbound.SecretVault
	oauth       outbound.OAuthClient
	now         Clock
	mu          sync.Mutex
	cache       map[string]models.TokenSet
	refreshing  map[string]*refreshCall
	locks       map[string]*sync.Mutex
	generations map[string]uint64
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
		generations: make(map[string]uint64),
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
	return b.saveLocked(ctx, accountID, tokens)
}

// saveLocked is Save for a caller that already holds the account's secret lock. It starts a new token generation.
func (b *TokenBook) saveLocked(ctx context.Context, accountID string, tokens models.TokenSet) error {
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
	b.generations[accountID]++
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
	tokens, _, err := b.snapshot(ctx, accountID)
	return tokens, err
}

// snapshot is Load plus the token generation the returned tokens belong to.
func (b *TokenBook) snapshot(ctx context.Context, accountID string) (models.TokenSet, uint64, error) {
	b.mu.Lock()
	cached, ok := b.cache[accountID]
	generation := b.generations[accountID]
	b.mu.Unlock()
	if ok {
		return cached, generation, nil
	}
	// The read and the cache write hold the account's lock, so a deletion that runs meanwhile is never undone by this cache.
	lock := b.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	raw, err := b.vault.Get(ctx, accountID, outbound.SecretToken)
	if errors.Is(err, cerrors.ErrSecretNotFound) {
		return models.TokenSet{}, 0, cerrors.ErrNotConnected
	}
	if err != nil {
		return models.TokenSet{}, 0, fmt.Errorf("decode stored token: %w", err)
	}
	var stored storedToken
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return models.TokenSet{}, 0, fmt.Errorf("%w: the stored token is unreadable", cerrors.ErrNotConnected)
	}
	tokens := models.TokenSet{AccessToken: stored.AccessToken, RefreshToken: stored.RefreshToken, ExpiresAt: stored.ExpiresAt}
	b.mu.Lock()
	b.cache[accountID] = tokens
	generation = b.generations[accountID]
	b.mu.Unlock()
	return tokens, generation, nil
}

// AccessToken returns a usable access token for the account, refreshing it first when it is about to expire.
// It returns errors.ErrUnauthorized when the provider refuses the refresh token; the account is then marked
// disconnected.
func (b *TokenBook) AccessToken(ctx context.Context, account models.Account) (string, error) {
	tokens, generation, err := b.snapshot(ctx, account.ID())
	if err != nil {
		return "", fmt.Errorf("load tokens: %w", err)
	}
	now := b.now()
	if tokens.Valid(now, tokenSkew) {
		return tokens.AccessToken, nil
	}
	refreshed, err := b.refreshOnce(ctx, account, tokens.RefreshToken, generation)
	if err != nil {
		return "", fmt.Errorf("refresh tokens: %w", err)
	}
	return refreshed.AccessToken, nil
}

// refreshOnce refreshes the tokens of the generation they were loaded from, or waits for the refresh already in flight.
func (b *TokenBook) refreshOnce(ctx context.Context, account models.Account, refreshToken string, generation uint64) (models.TokenSet, error) {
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

	tokens, err := b.refresh(ctx, account, refreshToken, generation)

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
// not fail the refresh the other callers wait for, and it is bounded by refreshTimeout. generation is the token
// generation the refresh started from: when a newer save replaced it, the outcome is discarded and the current tokens
// are returned instead.
func (b *TokenBook) refresh(ctx context.Context, account models.Account, refreshToken string, generation uint64) (models.TokenSet, error) {
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	secret, err := clientSecret(bounded, b.vault, account.ID())
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("read client secret: %w", err)
	}
	fresh, err := b.oauth.Refresh(bounded, account, secret, refreshToken)
	if errors.Is(err, cerrors.ErrUnauthorized) {
		if superseded := b.forgetRefused(bounded, account.ID(), generation); superseded {
			return b.Load(bounded, account.ID())
		}
		return models.TokenSet{}, cerrors.ErrUnauthorized
	}
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("refresh request: %w", err)
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = refreshToken
	}
	superseded, err := b.storeRefreshed(bounded, account.ID(), generation, fresh)
	if err != nil {
		return models.TokenSet{}, fmt.Errorf("store refreshed token: %w", err)
	}
	if superseded {
		return b.Load(bounded, account.ID())
	}
	return fresh, nil
}

// storeRefreshed saves the tokens of a successful refresh, unless a newer save replaced the generation it started from.
// It reports whether the outcome was superseded.
func (b *TokenBook) storeRefreshed(ctx context.Context, accountID string, generation uint64, fresh models.TokenSet) (bool, error) {
	lock := b.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	if b.currentGeneration(accountID) != generation {
		return true, nil
	}
	return false, b.saveLocked(ctx, accountID, fresh)
}

// forgetRefused drops the tokens a refused refresh was based on and marks the account disconnected, unless a newer save
// replaced the generation it started from: then the refusal concerns tokens that are no longer current, and nothing
// changes. It reports whether the outcome was superseded.
func (b *TokenBook) forgetRefused(ctx context.Context, accountID string, generation uint64) bool {
	lock := b.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	if b.currentGeneration(accountID) != generation {
		return true
	}
	b.Forget(accountID)
	b.markRefused(ctx, accountID)
	return false
}

// currentGeneration returns the token generation of an account now.
func (b *TokenBook) currentGeneration(accountID string) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.generations[accountID]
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
