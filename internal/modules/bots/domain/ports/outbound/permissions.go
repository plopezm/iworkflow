package outbound

import (
	"context"
	"time"
)

// PermissionDecision is the user's answer to a permission request.
type PermissionDecision string

const (
	// DecisionAllowOnce allows the requested target one time.
	DecisionAllowOnce PermissionDecision = "allow_once"
	// DecisionAllowAlways allows the requested target until the grant is revoked.
	DecisionAllowAlways PermissionDecision = "allow_always"
	// DecisionDeny refuses the request.
	DecisionDeny PermissionDecision = "deny"
)

// PermissionRequest is a request of a bot for an action outside its directory, awaiting the user or already decided.
// Decision is empty while the request is open. Actor is the id of the bot.
type PermissionRequest struct {
	ID     string
	Actor  string
	Action string
	Target string
	// Summary is what the request asks for, in words, when the request was made with one (a tool call). Empty otherwise.
	Summary string
	// Detail is the full text of what the request will run (the arguments of a tool call). Empty otherwise.
	Detail    string
	Decision  PermissionDecision
	DecidedBy string
	CreatedAt time.Time
	DecidedAt time.Time
}

// PermissionGrant is an allowance the user gave. Once grants are removed by their first use.
type PermissionGrant struct {
	ID        string
	Actor     string
	Action    string
	Target    string
	Once      bool
	DecidedBy string
	CreatedAt time.Time
}

// PermissionBook reads the permission requests and grants, and records the user's decisions and revocations. Every
// decision and revocation is audited before it takes effect (see the guard).
type PermissionBook interface {
	// ListOpenRequests returns the requests awaiting the user, oldest first.
	ListOpenRequests(ctx context.Context, limit int) ([]PermissionRequest, error)
	// ListDecidedRequests returns the decided requests, newest first.
	ListDecidedRequests(ctx context.Context, limit int) ([]PermissionRequest, error)
	// ListGrants returns the grants, newest first. A limit of zero or less returns every grant.
	ListGrants(ctx context.Context, limit int) ([]PermissionGrant, error)
	// Decide records the user's decision on an open request. It fails with ErrPermissionNotFound or ErrPermissionDecided.
	Decide(ctx context.Context, requestID string, decision PermissionDecision, decidedBy string) error
	// Revoke removes a grant. It fails with ErrGrantNotFound when the grant does not exist.
	Revoke(ctx context.Context, grantID string, decidedBy string) error
}

// ExceptionVetter checks that a host may be an exception at all, before it is stored: it refuses the machine itself,
// its loopback, unspecified and link-local addresses, and any name that resolves to one of them. It resolves the name, so
// a name that does not resolve is refused as well.
type ExceptionVetter interface {
	VetException(ctx context.Context, host string) error
}
