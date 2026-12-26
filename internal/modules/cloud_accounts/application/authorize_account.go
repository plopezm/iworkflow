package application

import (
	"context"
	"fmt"
	"net"
	"strings"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// defaultHTTPSPort is the port of an https URL without an explicit one.
const defaultHTTPSPort = "443"

// Authorization is what a provider adapter needs to reach the provider as one OAuth or AD FS account: the account, the
// hosts its bearer token may be sent to, and a source of valid access tokens. It holds no secret itself. The HTTP
// client that uses it lives in infrastructure (adapters/outbound/bearer), so this package stays free of net/http.
type Authorization struct {
	account models.Account
	hosts   []string
	tokens  *TokenBook
}

// Account is the account the authorization is for.
func (a Authorization) Account() models.Account { return a.account }

// AllowsHost says whether a bearer token may be sent to host:port (the URL host of a request). The comparison ignores
// case, and a missing port means the https default, 443. Another port of the same host is a different service.
func (a Authorization) AllowsHost(hostPort string) bool {
	got := normalizeHostPort(hostPort)
	for _, expected := range a.hosts {
		if got == normalizeHostPort(expected) {
			return true
		}
	}
	return false
}

// normalizeHostPort lowercases a host and adds the https default port when none is given.
func normalizeHostPort(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), defaultHTTPSPort)
}

// AccessToken returns a usable access token, refreshing it first when needed.
func (a Authorization) AccessToken(ctx context.Context) (string, error) {
	return a.tokens.AccessToken(ctx, a.account)
}

// AuthorizeAccount grants access to an OAuth or AD FS account. Password accounts have no bearer token.
type AuthorizeAccount struct {
	store    outbound.AccountStore
	tokens   *TokenBook
	hostsFor func(models.Account) ([]string, error)
}

// NewAuthorizeAccount builds the use case.
func NewAuthorizeAccount(store outbound.AccountStore, tokens *TokenBook) *AuthorizeAccount {
	return &AuthorizeAccount{store: store, tokens: tokens, hostsFor: models.ExpectedHosts}
}

// Execute returns the authorization of the account. It fails with errors.ErrWrongAuth for a password account.
func (a *AuthorizeAccount) Execute(ctx context.Context, accountID string) (Authorization, error) {
	account, err := a.store.Get(ctx, accountID)
	if err != nil {
		return Authorization{}, fmt.Errorf("read account: %w", err)
	}
	if account.Auth() == models.AuthPassword {
		return Authorization{}, cerrors.ErrWrongAuth
	}
	hosts, err := a.hostsFor(account)
	if err != nil {
		return Authorization{}, fmt.Errorf("provider hosts: %w", err)
	}
	return Authorization{account: account, hosts: hosts, tokens: a.tokens}, nil
}
