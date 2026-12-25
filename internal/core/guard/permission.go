package guard

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Action is an operation an actor asks to perform.
type Action string

const (
	// ActionRead reads a file; its target is a path.
	ActionRead Action = "read"
	// ActionWrite creates or replaces a file; its target is a path.
	ActionWrite Action = "write"
	// ActionEdit changes an existing file; its target is a path.
	ActionEdit Action = "edit"
	// ActionExec runs a command; its target is the command line and is matched exactly.
	ActionExec Action = "exec"
	// ActionNet reaches a network destination; its target is matched exactly.
	ActionNet Action = "net"
	// ActionHTTPRequest is an HTTP request that needs the user's permission in a conversation that read the web: a data-changing
	// one (POST, PUT, PATCH or DELETE), or a GET or HEAD to a URL the conversation has not seen. Its target is the method and the exact
	// URL, "METHOD URL", and is matched exactly. A grant of any other action never covers it.
	ActionHTTPRequest Action = "http_request"
)

// Decision is the user's answer to a pending request.
type Decision string

const (
	// DecisionAllowOnce allows the requested target one time.
	DecisionAllowOnce Decision = "allow_once"
	// DecisionAllowAlways allows the requested target and everything under it (for paths) until removed.
	DecisionAllowAlways Decision = "allow_always"
	// DecisionDeny refuses the request.
	DecisionDeny Decision = "deny"
)

// PendingID identifies a request that awaits the user's decision.
type PendingID string

// MaxDetailBytes bounds the detail of a request: the full text of what it will run, which the user reads before deciding.
const MaxDetailBytes int = 16 << 10

// Request asks guard to authorize one action. Target is a path for read, write and edit (a relative path is resolved
// against the actor's root) and the exact command line or destination for exec and net.
type Request struct {
	Actor  string
	Action Action
	Target string
	// Summary is the human-readable text of the request that the user reads when deciding it. It is stored with a pending
	// request and is not part of the match: the target alone decides what is covered.
	Summary string
	// Detail is the full text of what the request will run, for example the arguments of a tool call. It is stored with the
	// pending request and is not part of the match.
	Detail string
}

// Grant lets an actor perform an action on a target outside its root. A path grant covers that path and everything
// under it, never its parents or siblings.
type Grant struct {
	ID        string
	Actor     string
	Action    Action
	Target    string
	Once      bool
	DecidedBy string
	CreatedAt time.Time
}

// PendingRequest is a request awaiting the user, or one the user has already decided. Decision is empty while open.
type PendingRequest struct {
	ID        PendingID
	Request   Request
	Decision  Decision
	DecidedBy string
	CreatedAt time.Time
	DecidedAt time.Time
}

// Open reports whether the user has not decided the request yet.
func (p PendingRequest) Open() bool {
	return p.Decision == ""
}

// PermissionStore holds grants and pending requests. Implementations must make Consume and Resolve atomic: under
// concurrent calls, a one-time grant is removed by exactly one caller and a request is decided once.
type PermissionStore interface {
	// Find returns a grant that covers actor, action and target (see Covers). Find does not consume it. When several
	// grants match, a permanent grant is preferred over a one-time one.
	Find(ctx context.Context, actor string, action Action, target string) (Grant, bool, error)
	// Save stores a grant. The grant must be valid for its action (see Grant validation in this package).
	Save(ctx context.Context, grant Grant) error
	// Consume removes the one-time grant with grantID and reports true only to the caller that removed it.
	Consume(ctx context.Context, grantID string) (bool, error)
	// Pending returns the most recent request for exactly actor, action and target, open or decided.
	Pending(ctx context.Context, actor string, action Action, target string) (PendingRequest, bool, error)
	// RequestPermission records a request awaiting the user. If an open request already exists for the same actor,
	// action and target, it returns that request's id instead of creating another.
	RequestPermission(ctx context.Context, req Request) (PendingID, error)
	// Lookup returns the request with id, open or decided. It fails with ErrPendingNotFound when the store has no such request.
	Lookup(ctx context.Context, id PendingID) (PendingRequest, error)
	// Resolve records the user's decision on an open request. An allow decision creates the grant in the same step.
	// It fails with ErrPendingNotFound or ErrAlreadyDecided.
	Resolve(ctx context.Context, id PendingID, decision Decision, decidedBy string) (PendingRequest, error)
	// LookupGrant returns the grant with id. It fails with ErrGrantNotFound when the store has no such grant.
	LookupGrant(ctx context.Context, id string) (Grant, error)
	// RevokeGrant removes the grant with id, whatever its kind, and reports true only when it was there.
	RevokeGrant(ctx context.Context, id string) (bool, error)
}

func (a Action) valid() bool {
	switch a {
	case ActionRead, ActionWrite, ActionEdit, ActionExec, ActionNet, ActionHTTPRequest, ActionTool:
		return true
	}
	return false
}

// confined reports whether the action's target is a filesystem path that must stay inside the actor's root.
func (a Action) confined() bool {
	return a == ActionRead || a == ActionWrite || a == ActionEdit
}

func (d Decision) valid() bool {
	return d == DecisionAllowOnce || d == DecisionAllowAlways || d == DecisionDeny
}

func (d Decision) allows() bool {
	return d == DecisionAllowOnce || d == DecisionAllowAlways
}

// ValidateRequest reports whether a request is well formed, as the guard checks it before it decides anything.
func ValidateRequest(req Request) error {
	return req.validate()
}

// ValidateGrant reports whether a grant is well formed, as the guard and the stores check it before they keep it.
func ValidateGrant(grant Grant) error {
	return grant.validate()
}

func (r Request) validate() error {
	if strings.TrimSpace(r.Actor) == "" {
		return fmt.Errorf("%w: actor is empty", ErrInvalidRequest)
	}
	if !r.Action.valid() {
		return fmt.Errorf("%w: unknown action %q", ErrInvalidRequest, r.Action)
	}
	if r.Target == "" || strings.ContainsRune(r.Target, 0) {
		return fmt.Errorf("%w: target is empty or contains a NUL byte", ErrInvalidRequest)
	}
	if len(r.Summary) > MaxSummaryBytes || strings.ContainsRune(r.Summary, 0) {
		return fmt.Errorf("%w: summary is longer than %d bytes or contains a NUL byte", ErrInvalidRequest, MaxSummaryBytes)
	}
	// A detail is refused above the limit, never cut: the user must read what will run, whole.
	if len(r.Detail) > MaxDetailBytes || strings.ContainsRune(r.Detail, 0) {
		return fmt.Errorf("%w: detail is longer than %d bytes or contains a NUL byte", ErrInvalidRequest, MaxDetailBytes)
	}
	if r.Action == ActionTool && !validToolTarget(r.Target) {
		return fmt.Errorf("%w: a tool request needs a scope and the digest of its arguments", ErrInvalidRequest)
	}
	return nil
}

func (g Grant) validate() error {
	if g.ID == "" {
		return fmt.Errorf("%w: grant id is empty", ErrInvalidRequest)
	}
	if strings.TrimSpace(g.Actor) == "" {
		return fmt.Errorf("%w: grant actor is empty", ErrInvalidRequest)
	}
	if !g.Action.valid() {
		return fmt.Errorf("%w: unknown grant action %q", ErrInvalidRequest, g.Action)
	}
	if g.Action.confined() {
		if !filepath.IsAbs(g.Target) || filepath.Clean(g.Target) != g.Target {
			return fmt.Errorf("%w: path grant must be a clean absolute path", ErrInvalidRequest)
		}
		return nil
	}
	if g.Action == ActionTool {
		// A one-time tool grant names its exact call; an always grant names its scope only.
		if g.Once && !validToolTarget(g.Target) {
			return fmt.Errorf("%w: a one-time tool grant needs the digest of its arguments", ErrInvalidRequest)
		}
		if !g.Once && !validToolScope(g.Target) {
			return fmt.Errorf("%w: an always tool grant names a scope only", ErrInvalidRequest)
		}
		return nil
	}
	if g.Target == "" || strings.ContainsRune(g.Target, 0) {
		return fmt.Errorf("%w: grant target is empty or contains a NUL byte", ErrInvalidRequest)
	}
	return nil
}

// Covers reports whether a grant on granted allows action on target. For path actions the grant covers that path and
// everything under it. It never covers a parent, nor a sibling that only shares a name prefix ("/data/bot1" does not
// cover "/data/bot10"). Exec and net grants match exactly. Path arguments must be clean and absolute, or nothing is
// covered.
func Covers(action Action, granted, target string) bool {
	if granted == "" || target == "" {
		return false
	}
	if action == ActionHTTPRequest {
		return coversHTTP(granted, target)
	}
	if action == ActionTool {
		return coversTool(granted, target)
	}
	if !action.confined() {
		return granted == target
	}
	if !filepath.IsAbs(granted) || !filepath.IsAbs(target) {
		return false
	}
	if filepath.Clean(granted) != granted || filepath.Clean(target) != target {
		return false
	}
	if granted == target {
		return true
	}
	prefix := granted
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(target, prefix)
}

// GrantCovers reports whether a stored grant allows the action on the target. It is Covers, with one rule for the grants that
// predate the detail of an http request: a one-time grant stored with only the method and the URL covers no request, so the
// user answers again. Such a grant would otherwise cover every body and header of its URL.
func GrantCovers(grant Grant, action Action, target string) bool {
	if action == ActionHTTPRequest && grant.Once && !strings.Contains(grant.Target, httpDetailSeparator) {
		return false
	}
	if action == ActionTool && grant.Once && !strings.Contains(grant.Target, httpDetailSeparator) {
		return false
	}
	// A stored always grant for an agent-starting scope covers nothing: those scopes take one-time answers only.
	if action == ActionTool && !grant.Once && onceOnlyScope(grant.Target) {
		return false
	}
	return Covers(action, grant.Target, target)
}

// coversHTTP reports whether a grant on granted allows the http request target. A one-time grant names the request with its
// detail (see HTTPRequestTarget), so it covers that request only. An always grant names the method and the URL, so it covers
// every request of them.
func coversHTTP(granted, target string) bool {
	if strings.Contains(granted, httpDetailSeparator) {
		return granted == target
	}
	return granted == HTTPRequestBase(target)
}

func sameRequest(a, b Request) bool {
	return a.Actor == b.Actor && a.Action == b.Action && a.Target == b.Target
}
