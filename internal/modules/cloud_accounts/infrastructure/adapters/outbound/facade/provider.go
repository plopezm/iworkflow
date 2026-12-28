// Package facade opens the mail and drive of one cloud account: it picks the provider adapter of the account's kind and
// gives it an HTTP client that already authenticates its requests. The adapters never see a token or a password.
package facade

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync"
	"time"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/ews"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/msgraph"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth/bearer"
)

// passwordClientTimeout bounds one request of a password account, the same bound a bearer client has.
const passwordClientTimeout = 2 * time.Minute

// Connection is the mail and the drive of one account, ready to use. Files is nil for an account with no drive.
type Connection struct {
	Account models.Account
	Mail    outbound.Mail
	Files   outbound.Files
}

// Provider opens the connections of the accounts. It keeps one authenticated client per password account, because NTLM
// ties its handshake to one connection; the client is rebuilt when the stored password changes.
type Provider struct {
	store       outbound.AccountStore
	authorizer  *bearer.Authorizer
	credentials *application.PasswordCredentials

	mu        sync.Mutex
	passwords map[string]passwordClient
}

// passwordClient is a cached client with the digest of the credentials it was built with. The digest, not the password,
// is what the cache compares.
type passwordClient struct {
	digest [sha256.Size]byte
	client *http.Client
}

// NewProvider builds the provider over the account store, the bearer authorizer of OAuth and AD FS accounts and the
// credentials of password accounts.
func NewProvider(store outbound.AccountStore, authorizer *bearer.Authorizer, credentials *application.PasswordCredentials) *Provider {
	return &Provider{store: store, authorizer: authorizer, credentials: credentials, passwords: map[string]passwordClient{}}
}

// Open returns the connection of an account. It fails with errors.ErrAccountNotFound for an unknown account and with
// errors.ErrNotConnected for a password account with no stored password. It makes no network call.
func (p *Provider) Open(ctx context.Context, accountID string) (Connection, error) {
	account, err := p.store.Get(ctx, accountID)
	if err != nil {
		return Connection{}, fmt.Errorf("read account: %w", err)
	}
	if account.Auth() == models.AuthPassword {
		return p.openPassword(ctx, account)
	}
	client, err := p.authorizer.Client(ctx, accountID)
	if err != nil {
		return Connection{}, fmt.Errorf("authorize account: %w", err)
	}
	return openWith(account, client)
}

// openWith builds the adapters of an authenticated client for the kind of the account.
func openWith(account models.Account, client *http.Client) (Connection, error) {
	switch account.Kind() {
	case models.KindGoogle:
		return Connection{Account: account, Mail: google.NewMail(client, ""), Files: google.NewFiles(client, "")}, nil
	case models.KindMicrosoft:
		return Connection{Account: account, Mail: msgraph.NewMail(client, ""), Files: msgraph.NewFiles(client, "")}, nil
	case models.KindExchange:
		return Connection{Account: account, Mail: ews.NewMail(client, account.Settings().EWSURL)}, nil
	default:
		return Connection{}, fmt.Errorf("%w: unknown kind %q", cerrors.ErrInvalidAccount, account.Kind())
	}
}

// openPassword opens an Exchange account with a user name and password, through the cached client of the account.
func (p *Provider) openPassword(ctx context.Context, account models.Account) (Connection, error) {
	creds, err := p.credentials.Execute(ctx, account.ID())
	if err != nil {
		return Connection{}, fmt.Errorf("read credentials: %w", err)
	}
	client := p.passwordClientOf(account.ID(), creds)
	return openWith(account, client)
}

// passwordClientOf returns the client of a password account, building it on first use or when the credentials changed.
// The transport authenticates only over https, only to the host of the first request, and the client follows no redirect
// to another host (ews.NewMail adds that check to the copy it makes).
func (p *Provider) passwordClientOf(accountID string, creds application.Credentials) *http.Client {
	digest := sha256.Sum256([]byte(creds.UserName + "\x00" + creds.Password))
	p.mu.Lock()
	defer p.mu.Unlock()
	if cached, ok := p.passwords[accountID]; ok && cached.digest == digest {
		return cached.client
	}
	client := &http.Client{
		Transport: ews.NewPasswordTransport(nil, creds.UserName, creds.Password),
		Timeout:   passwordClientTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return cerrors.ErrRedirectRefused
		},
	}
	p.passwords[accountID] = passwordClient{digest: digest, client: client}
	return client
}

// Forget drops the cached client of an account, for example when the account is deleted.
func (p *Provider) Forget(accountID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.passwords, accountID)
}
