package guard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrOutsideRoot reports that a path resolves outside the actor's root.
var ErrOutsideRoot error = errors.New("path is outside the actor's root")

// ErrInvalidPath reports an empty, NUL-containing or looping path.
var ErrInvalidPath error = errors.New("invalid path")

// ErrInvalidRoot reports an empty, relative, NUL-containing, missing or non-directory root.
var ErrInvalidRoot error = errors.New("invalid root directory")

// ErrInvalidRequest reports a malformed request, grant, decision or identifier.
var ErrInvalidRequest error = errors.New("invalid request")

// ErrInvalidConfig reports a missing dependency in a constructor.
var ErrInvalidConfig error = errors.New("invalid guard configuration")

// ErrPermissionRequired reports that the user must decide before the action may run. Errors carrying it are
// *PermissionRequiredError and expose the pending request id.
var ErrPermissionRequired error = errors.New("permission required from the user")

// ErrDenied reports that the user refused the request, or that the request was refused without asking the user.
var ErrDenied error = errors.New("permission denied")

// ErrPendingNotFound reports that no pending request has the given id.
var ErrPendingNotFound error = errors.New("pending permission request not found")

// ErrGrantNotFound reports that no grant has the given id.
var ErrGrantNotFound error = errors.New("grant not found")

// ErrAlreadyDecided reports an attempt to decide a request that already has a decision.
var ErrAlreadyDecided error = errors.New("permission request already decided")

// PermissionRequiredError reports the pending request that must be decided. It unwraps to ErrPermissionRequired.
type PermissionRequiredError struct {
	PendingID PendingID
}

// Error describes the required permission and its pending id.
func (e *PermissionRequiredError) Error() string {
	return fmt.Sprintf("%s: pending request %s", ErrPermissionRequired.Error(), e.PendingID)
}

// Unwrap returns ErrPermissionRequired so errors.Is matches it.
func (e *PermissionRequiredError) Unwrap() error {
	return ErrPermissionRequired
}

// Clock supplies the current time, so decisions and audit events can be tested.
type Clock interface {
	Now() time.Time
}

// IDGenerator supplies unique identifiers for grants and pending requests.
type IDGenerator interface {
	NewID() string
}

// Auditor records guard events. An error from Record is never ignored: Authorize and Resolve return it.
type Auditor interface {
	Record(ctx context.Context, event Event) error
}

// RootLookup returns the absolute directory assigned to an actor.
type RootLookup func(ctx context.Context, actor string) (string, error)

// Outcome is what happened to one authorization or resolution.
type Outcome string

const (
	// OutcomeAllowedInside means the path was inside the actor's root.
	OutcomeAllowedInside Outcome = "allowed_inside_root"
	// OutcomeRequested means a pending request was created or already awaited the user.
	OutcomeRequested Outcome = "permission_requested"
	// OutcomeGrantedUse means an existing grant allowed the action.
	OutcomeGrantedUse Outcome = "granted_use"
	// OutcomeDenied means the action was refused.
	OutcomeDenied Outcome = "denied"
	// OutcomeError means the decision could not be made; the action is not allowed.
	OutcomeError Outcome = "error"
	// OutcomeResolved means the user decided a pending request.
	OutcomeResolved Outcome = "resolved"
	// OutcomeRevoked means the user removed a grant.
	OutcomeRevoked Outcome = "revoked"
	// OutcomeRunStarted means a command was about to start; it is recorded before the process exists.
	OutcomeRunStarted Outcome = "run_started"
	// OutcomeRunFinished means a command process ended, by itself or killed by the executor.
	OutcomeRunFinished Outcome = "run_finished"
	// OutcomeSandboxReady means an operating-system sandbox passed its self-test and confines commands.
	OutcomeSandboxReady Outcome = "sandbox_ready"
	// OutcomeSandboxUnavailable means no operating-system sandbox passed its self-test; commands need grants.
	OutcomeSandboxUnavailable Outcome = "sandbox_unavailable"
)

// Event is one audit record. The run fields (RunID, Sandboxed, ExitCode, Duration, TimedOut) are set only on command
// events; ExitCode and Duration are meaningful on run_finished.
type Event struct {
	Time      time.Time
	Actor     string
	Action    Action
	Target    string
	Outcome   Outcome
	Decision  Decision
	DecidedBy string
	PendingID PendingID
	Err       error
	RunID     string
	Sandboxed bool
	ExitCode  int
	Duration  time.Duration
	TimedOut  bool
}

// Config holds the dependencies of a Guard. All fields are required.
type Config struct {
	Roots   RootLookup
	Store   PermissionStore
	Auditor Auditor
	Clock   Clock
}

// Guard decides whether an actor may perform an action. It holds no mutable state; concurrent use is safe when its
// store is.
type Guard struct {
	roots   RootLookup
	store   PermissionStore
	auditor Auditor
	clock   Clock
}

// NewGuard builds a Guard. It fails with ErrInvalidConfig when a dependency is nil.
func NewGuard(cfg Config) (*Guard, error) {
	if cfg.Roots == nil || cfg.Store == nil || cfg.Auditor == nil || cfg.Clock == nil {
		return nil, fmt.Errorf("%w: roots, store, auditor and clock are required", ErrInvalidConfig)
	}
	return &Guard{roots: cfg.Roots, store: cfg.Store, auditor: cfg.Auditor, clock: cfg.Clock}, nil
}

// authResult carries what the audit event needs out of the decision.
type authResult struct {
	target  string
	outcome Outcome
	pending PendingID
	// heldGrant is the one-time grant a held authorization uses; it is consumed only by Hold.Release.
	heldGrant string
}

// Hold is a one-time grant that a request has used but not consumed yet. Release consumes it once the request has been
// answered. A request that stops before its answer (a redirect that needs its own permission, a failed connection) releases
// nothing, so the grant is still there for the retry. Only requests that change no data are held (see AuthorizeHeld).
type Hold struct {
	guard   *Guard
	grantID string
}

// Release consumes the held grant. It does not fail when another call consumed the grant first; the request it allowed has
// already been answered either way.
func (h *Hold) Release(ctx context.Context) error {
	if _, err := h.guard.store.Consume(ctx, h.grantID); err != nil {
		return fmt.Errorf("consume one-time grant: %w", err)
	}
	return nil
}

// Authorize decides one request and records the outcome. It returns nil only when the action is allowed:
//   - a path inside the actor's root for read, write or edit;
//   - a grant that covers the request (a one-time grant is consumed by this call).
//
// Otherwise it returns ErrDenied (the user refused, or the path climbs out of a missing tail),
// a *PermissionRequiredError (a pending request now awaits the user; without an answer the action stays denied), or
// another error when the decision could not be made. Every failure is a denial. If recording the audit event fails,
// the decision is still returned, joined with the audit error, so an audit failure never turns a denial into an allow.
func (g *Guard) Authorize(ctx context.Context, req Request) error {
	_, err := g.authorizeAndAudit(ctx, req, false)
	return err
}

// AuthorizeHeld is Authorize for a request that changes no data and can be stopped before its answer. A one-time grant it
// uses is not consumed here: the returned Hold consumes it when the request is answered. The result is nil when the request
// needs no held grant (for instance, a permanent grant or a path inside the root). It is for reads only: a request that
// changes data must use Authorize, so its one-time grant is spent before it is sent.
func (g *Guard) AuthorizeHeld(ctx context.Context, req Request) (*Hold, error) {
	return g.authorizeAndAudit(ctx, req, true)
}

// authorizeAndAudit decides the request, records its outcome, and returns the hold of a held one-time grant, if any.
func (g *Guard) authorizeAndAudit(ctx context.Context, req Request, held bool) (*Hold, error) {
	res, err := g.authorize(ctx, req, held)
	event := Event{
		Time:      g.clock.Now(),
		Actor:     req.Actor,
		Action:    req.Action,
		Target:    res.target,
		Outcome:   res.outcome,
		PendingID: res.pending,
		Err:       err,
	}
	if auditErr := g.auditor.Record(ctx, event); auditErr != nil {
		return nil, errors.Join(err, fmt.Errorf("record audit event: %w", auditErr))
	}
	if err != nil || res.heldGrant == "" {
		return nil, err
	}
	return &Hold{guard: g, grantID: res.heldGrant}, nil
}

func (g *Guard) authorize(ctx context.Context, req Request, held bool) (authResult, error) {
	res := authResult{target: req.Target, outcome: OutcomeError}
	if err := req.validate(); err != nil {
		return res, err
	}
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("authorize: %w", err)
	}
	if !req.Action.confined() {
		return g.authorizeGrant(ctx, req, res, held)
	}
	root, err := g.roots(ctx, req.Actor)
	if err != nil {
		return res, fmt.Errorf("look up root of %s: %w", req.Actor, err)
	}
	realRoot, resolved, err := resolvePath(root, req.Target)
	if err != nil {
		if errors.Is(err, ErrOutsideRoot) {
			res.outcome = OutcomeDenied
			return res, fmt.Errorf("%w: %w", ErrDenied, err)
		}
		return res, err
	}
	res.target = resolved
	if within(realRoot, resolved) {
		res.outcome = OutcomeAllowedInside
		return res, nil
	}
	return g.authorizeGrant(ctx, Request{Actor: req.Actor, Action: req.Action, Target: resolved}, res, held)
}

// authorizeGrant handles a request outside the root (or any exec or net request): it looks for a grant, then for the
// user's earlier decision, and otherwise asks the user. req.Target is already the real path for path actions.
func (g *Guard) authorizeGrant(ctx context.Context, req Request, res authResult, held bool) (authResult, error) {
	grant, found, err := g.store.Find(ctx, req.Actor, req.Action, req.Target)
	if err != nil {
		return res, fmt.Errorf("find grant: %w", err)
	}
	if found {
		if !grant.Once {
			res.outcome = OutcomeGrantedUse
			return res, nil
		}
		if held {
			res.outcome = OutcomeGrantedUse
			res.heldGrant = grant.ID
			return res, nil
		}
		consumed, err := g.store.Consume(ctx, grant.ID)
		if err != nil {
			return res, fmt.Errorf("consume one-time grant: %w", err)
		}
		if consumed {
			res.outcome = OutcomeGrantedUse
			return res, nil
		}
		// Another call consumed this one-time grant first; treat the request as having no grant.
	}
	latest, decided, err := g.store.Pending(ctx, req.Actor, req.Action, req.Target)
	if err != nil {
		return res, fmt.Errorf("look up pending request: %w", err)
	}
	if decided && latest.Decision == DecisionDeny {
		res.outcome = OutcomeDenied
		return res, ErrDenied
	}
	id, err := g.store.RequestPermission(ctx, req)
	if err != nil {
		return res, fmt.Errorf("request permission: %w", err)
	}
	res.outcome = OutcomeRequested
	res.pending = id
	return res, &PermissionRequiredError{PendingID: id}
}

// Resolve records the user's decision on a pending request. The decision takes effect only after its audit record is
// written: when the record cannot be written, nothing changes, the request stays open and the decision can be given
// again. An allow decision creates the grant in the store. A decision that fails after its record was written is recorded
// again as an error, so the trail shows that it did not take effect.
func (g *Guard) Resolve(ctx context.Context, id PendingID, decision Decision, decidedBy string) error {
	event := Event{Outcome: OutcomeResolved, Decision: decision, DecidedBy: decidedBy, PendingID: id}
	pending, err := g.openRequest(ctx, id, decision, decidedBy)
	if err != nil {
		return g.recordFailedDecision(ctx, event, err)
	}
	event.Time = g.clock.Now()
	event.Actor, event.Action, event.Target = pending.Request.Actor, pending.Request.Action, pending.Request.Target
	if auditErr := g.auditor.Record(ctx, event); auditErr != nil {
		return fmt.Errorf("record audit event, decision not taken: %w", auditErr)
	}
	if _, err := g.store.Resolve(ctx, id, decision, decidedBy); err != nil {
		return g.recordFailedDecision(ctx, event, fmt.Errorf("resolve %s: %w", id, err))
	}
	return nil
}

// openRequest validates the decision and returns the request it decides, which must be open.
func (g *Guard) openRequest(ctx context.Context, id PendingID, decision Decision, decidedBy string) (PendingRequest, error) {
	if !decision.valid() {
		return PendingRequest{}, fmt.Errorf("%w: unknown decision %q", ErrInvalidRequest, decision)
	}
	if strings.TrimSpace(decidedBy) == "" {
		return PendingRequest{}, fmt.Errorf("%w: decided by is empty", ErrInvalidRequest)
	}
	if id == "" {
		return PendingRequest{}, fmt.Errorf("%w: pending id is empty", ErrInvalidRequest)
	}
	pending, err := g.store.Lookup(ctx, id)
	if err != nil {
		return PendingRequest{}, fmt.Errorf("resolve %s: %w", id, err)
	}
	if !pending.Open() {
		return PendingRequest{}, fmt.Errorf("resolve %s: %w", id, ErrAlreadyDecided)
	}
	return pending, nil
}

// Revoke removes a grant the user gave. Like Resolve, it writes its audit record first and takes effect only after
// the record is written: when the record cannot be written, the grant stays. A removal that fails after its record is
// recorded again as an error.
func (g *Guard) Revoke(ctx context.Context, grantID string, decidedBy string) error {
	if strings.TrimSpace(decidedBy) == "" {
		return fmt.Errorf("%w: decided by is empty", ErrInvalidRequest)
	}
	if grantID == "" {
		return fmt.Errorf("%w: grant id is empty", ErrInvalidRequest)
	}
	event := Event{Outcome: OutcomeRevoked, DecidedBy: decidedBy}
	grant, err := g.store.LookupGrant(ctx, grantID)
	if err != nil {
		return g.recordFailedDecision(ctx, event, fmt.Errorf("revoke %s: %w", grantID, err))
	}
	event.Time = g.clock.Now()
	event.Actor, event.Action, event.Target = grant.Actor, grant.Action, grant.Target
	if auditErr := g.auditor.Record(ctx, event); auditErr != nil {
		return fmt.Errorf("record audit event, revoke not taken: %w", auditErr)
	}
	removed, err := g.store.RevokeGrant(ctx, grantID)
	if err != nil {
		return g.recordFailedDecision(ctx, event, fmt.Errorf("revoke %s: %w", grantID, err))
	}
	if !removed {
		return g.recordFailedDecision(ctx, event, fmt.Errorf("revoke %s: %w", grantID, ErrGrantNotFound))
	}
	return nil
}

// recordFailedDecision records a decision or a removal that did not take effect and returns its error, joined with a
// failure to record it.
func (g *Guard) recordFailedDecision(ctx context.Context, event Event, err error) error {
	event.Outcome = OutcomeError
	event.Err = err
	event.Time = g.clock.Now()
	auditCtx, cancel := afterTheFact(ctx)
	defer cancel()
	if auditErr := g.auditor.Record(auditCtx, event); auditErr != nil {
		return errors.Join(err, fmt.Errorf("record audit event: %w", auditErr))
	}
	return err
}

// afterTheFactTimeout bounds the write of a record that follows an action which already happened or failed.
const afterTheFactTimeout = 5 * time.Second

// afterTheFact is the context of such a record: it is not cancelled with the action's context, so the record is still
// written after a cancellation, but a stuck audit sink cannot hold the caller forever.
func afterTheFact(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), afterTheFactTimeout)
}
