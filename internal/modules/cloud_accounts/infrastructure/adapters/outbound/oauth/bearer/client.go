// Package bearer builds the authenticated *http.Client of an OAuth or AD FS account. The client injects the bearer token,
// sends it only over https to the provider hosts of the account, and never follows a redirect.
package bearer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/transmit"
)

// clientTimeout bounds one request made by a provider adapter.
const clientTimeout = 2 * time.Minute

var (
	errNotHTTPS    = errors.New("bearer tokens are sent over https only")
	errHostRefused = errors.New("the request host is not a provider host of this account")
)

// Authorizer turns the authorization of an account into an *http.Client.
type Authorizer struct {
	authorize *application.AuthorizeAccount
	base      http.RoundTripper
}

// NewAuthorizer builds the authorizer. base performs the requests once the checks pass; nil means the default
// transport.
func NewAuthorizer(authorize *application.AuthorizeAccount, base http.RoundTripper) *Authorizer {
	if base == nil {
		base = http.DefaultTransport
	}
	return &Authorizer{authorize: authorize, base: base}
}

// Client returns the authenticated client of the account. It fails with errors.ErrWrongAuth for a password account.
func (a *Authorizer) Client(ctx context.Context, accountID string) (*http.Client, error) {
	grant, err := a.authorize.Execute(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("authorize account: %w", err)
	}
	return NewClient(grant, a.base), nil
}

// NewClient wraps base with the bearer checks of one authorization.
func NewClient(grant application.Authorization, base http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: &transport{grant: grant, base: base},
		Timeout:   clientTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return cerrors.ErrRedirectRefused
		},
	}
}

type transport struct {
	grant application.Authorization
	base  http.RoundTripper
}

// RoundTrip checks the scheme and the host before it reads a token, so a token never reaches another host.
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, errNotHTTPS
	}
	if !t.grant.AllowsHost(req.URL.Host) {
		return nil, errHostRefused
	}
	// A token refresh is a request of its own, not the message: its writes never count as a sent message.
	resume := transmit.Pause(req.Context())
	token, err := t.grant.AccessToken(req.Context())
	resume()
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	authorized := req.Clone(req.Context())
	authorized.Header.Set("Authorization", "Bearer "+token)
	resp, err := t.base.RoundTrip(authorized)
	if err != nil {
		return nil, fmt.Errorf("provider request: %w", err)
	}
	return resp, nil
}
