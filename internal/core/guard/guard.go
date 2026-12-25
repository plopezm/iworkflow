package guard

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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

// ErrProtected is wrapped with ErrDenied when a path lies in a denied directory (see Config.Denied): the app's own data, which
// no path action reaches.
var ErrProtected error = errors.New("the app's own data is never reached by a bot")

// ErrPendingNotFound reports that no pending request has the given id.
var ErrPendingNotFound error = errors.New("pending permission request not found")

// ErrGrantNotFound reports that no grant has the given id.
var ErrGrantNotFound error = errors.New("grant not found")

// ErrAlreadyDecided reports an attempt to decide a request that already has a decision.
var ErrAlreadyDecided error = errors.New("permission request already decided")

// AuditError reports that the audit record of a decision could not be written. It is returned beside the decision it records, so a
// caller that reports a pending or refused answer reports this failure too.
type AuditError struct {
	Err error
}

// Error names the failed record.
func (e *AuditError) Error() string { return "record audit event: " + e.Err.Error() }

// Unwrap returns the error of the audit sink.
func (e *AuditError) Unwrap() error { return e.Err }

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
	// OutcomeAllowedExtra means the path was inside an extra root assigned to the actor, for the action it allows.
	OutcomeAllowedExtra Outcome = "allowed_extra_root"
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

// Config holds the dependencies of a Guard. Roots, Store, Auditor and Clock are required. Extra is optional: without it
// the actor has only its root and its grants.
type Config struct {
	Roots   RootLookup
	Store   PermissionStore
	Auditor Auditor
	Clock   Clock
	// Extra lists the directories outside the root that the user assigned to an actor (see ExtraRoot).
	Extra ExtraRootLookup
	// Denied lists real, absolute directories that no path action reaches, whatever the root, the assignments or the user's
	// permission: the app's own data folder, which holds the bots' databases and tokens. A path inside one is refused before
	// any other rule, and nothing is asked.
	Denied []string
}

// Guard decides whether an actor may perform an action. It holds no mutable state; concurrent use is safe when its
// store is.
type Guard struct {
	roots   RootLookup
	store   PermissionStore
	auditor Auditor
	clock   Clock
	extra   ExtraRootLookup
	denied  []string
}

// NewGuard builds a Guard. It fails with ErrInvalidConfig when a dependency is nil.
func NewGuard(cfg Config) (*Guard, error) {
	if cfg.Roots == nil || cfg.Store == nil || cfg.Auditor == nil || cfg.Clock == nil {
		return nil, fmt.Errorf("%w: roots, store, auditor and clock are required", ErrInvalidConfig)
	}
	denied := make([]string, 0, len(cfg.Denied))
	for _, dir := range cfg.Denied {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return nil, fmt.Errorf("%w: denied directory %q must be a clean absolute path", ErrInvalidConfig, dir)
		}
		denied = append(denied, dir)
	}
	return &Guard{roots: cfg.Roots, store: cfg.Store, auditor: cfg.Auditor, clock: cfg.Clock, extra: cfg.Extra, denied: denied}, nil
}

// authResult carries what the audit event needs out of the decision.
type authResult struct {
	target  string
	outcome Outcome
	pending PendingID
	// claimed says a one-time grant covered the request and this call consumed it.
	claimed bool
	// spent is the one-time grant this call consumed, so it can be put back when the call's record cannot be written.
	spent *Grant
	// root is the configured root that confines the target: the actor's root or an extra root. It is empty when a grant
	// covers the target, or when the request is denied.
	root string
}

// Authorize decides one request and records the outcome. It returns nil only when the action is allowed:
//   - a path inside the actor's root for read, write or edit, with full permissions: an assigned workspace that is the root or
//     lies inside it changes nothing there;
//   - a path outside the actor's root inside an extra root assigned to the actor (for write and edit only when the root is writable);
//   - a grant that covers the request (a one-time grant is consumed by this call).
//
// Otherwise it returns ErrDenied (the user refused, or the path climbs out of a missing tail),
// or a PermissionRequiredError carrying the id of the pending request the user must decide.
func (g *Guard) Authorize(ctx context.Context, req Request) error {
	_, err := g.authorizeAndAudit(ctx, req)
	return err
}

// AuthorizeIn is Authorize that also returns the configured root that confines the target: the actor's root or the extra root
// it lies in. It returns "" when a grant covers the target. The caller opens the file with that root, so the decision and
// the access use the same one.
func (g *Guard) AuthorizeIn(ctx context.Context, req Request) (string, error) {
	res, err := g.authorizeAndAudit(ctx, req)
	if err != nil {
		// A refusal, or an allow whose audit record failed, grants no root: the caller must not open anything.
		return "", err
	}
	return res.root, nil
}

// AuthorizeClaim is Authorize that also says whether a one-time grant covered the request and this call consumed it. Only one
// of several concurrent calls under the same one-time grant gets true: the grant is claimed before anything is sent, and a
// caller that stops after the claim has spent it.
func (g *Guard) AuthorizeClaim(ctx context.Context, req Request) (bool, error) {
	res, err := g.authorizeAndAudit(ctx, req)
	if err != nil {
		// A failed call keeps no claim: when its record could not be written, the grant it spent was put back.
		return false, err
	}
	return res.claimed, nil
}

// authorizeAndAudit decides the request and records its outcome.
func (g *Guard) authorizeAndAudit(ctx context.Context, req Request) (authResult, error) {
	res, err := g.authorize(ctx, req)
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
		// A one-time grant this call consumed is put back: a call whose record was not written has not used the answer.
		if res.spent != nil {
			restoreCtx, cancel := afterTheFact(ctx)
			defer cancel()
			if restoreErr := g.store.Save(restoreCtx, *res.spent); restoreErr != nil {
				return res, errors.Join(err, &AuditError{Err: auditErr}, fmt.Errorf("restore one-time grant %s: %w", res.spent.ID, restoreErr))
			}
		}
		return res, errors.Join(err, &AuditError{Err: auditErr})
	}
	return res, err
}

func (g *Guard) authorize(ctx context.Context, req Request) (authResult, error) {
	res := authResult{target: req.Target, outcome: OutcomeError}
	if err := req.validate(); err != nil {
		return res, err
	}
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("authorize: %w", err)
	}
	if !req.Action.confined() {
		return g.authorizeGrant(ctx, req, res)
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
	// A denied directory is refused before any other rule, so neither the actor's root, nor an assignment, nor a grant reaches it.
	for _, dir := range g.denied {
		if within(dir, resolved) {
			res.outcome = OutcomeDenied
			return res, fmt.Errorf("%w: %w", ErrDenied, ErrProtected)
		}
	}
	// The actor's own directory confines every path inside it, with full permissions: an assigned workspace that is the directory or
	// lies inside it narrows nothing there, and the assignments are not even read. Only a path outside the directory is judged by
	// the assigned extra roots that hold it.
	if within(realRoot, resolved) {
		res.outcome = OutcomeAllowedInside
		res.root = root
		return res, nil
	}
	extra, confined, err := g.extraRoot(ctx, req, resolved)
	if err != nil {
		return res, err
	}
	if confined {
		if extra != "" {
			res.outcome = OutcomeAllowedExtra
			res.root = extra
			return res, nil
		}
		return g.authorizeGrant(ctx, Request{Actor: req.Actor, Action: req.Action, Target: resolved}, res)
	}
	return g.authorizeGrant(ctx, Request{Actor: req.Actor, Action: req.Action, Target: resolved}, res)
}

// authorizeGrant handles a request outside the root (or any exec or net request): it looks for a grant, then for the
// user's earlier decision, and otherwise asks the user. req.Target is already the real path for path actions.
func (g *Guard) authorizeGrant(ctx context.Context, req Request, res authResult) (authResult, error) {
	// An exact deny the user gave earlier comes before every grant: an allow-always answer for a wider scope never reopens it.
	latest, decided, err := g.store.Pending(ctx, req.Actor, req.Action, req.Target)
	if err != nil {
		return res, fmt.Errorf("look up pending request: %w", err)
	}
	if decided && latest.Decision == DecisionDeny {
		res.outcome = OutcomeDenied
		return res, ErrDenied
	}
	grant, found, err := g.store.Find(ctx, req.Actor, req.Action, req.Target)
	if err != nil {
		return res, fmt.Errorf("find grant: %w", err)
	}
	if found {
		if !grant.Once {
			res.outcome = OutcomeGrantedUse
			return res, nil
		}
		consumed, err := g.store.Consume(ctx, grant.ID)
		if err != nil {
			return res, fmt.Errorf("consume one-time grant: %w", err)
		}
		if consumed {
			res.outcome = OutcomeGrantedUse
			res.claimed = true
			res.spent = &grant
			return res, nil
		}
		// Another call consumed this one-time grant first; treat the request as having no grant.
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
	if decision == DecisionAllowAlways && OnceOnlyRequest(pending.Request.Action, pending.Request.Target) {
		return PendingRequest{}, fmt.Errorf("%w: resolve %s: this action takes a one-time answer only", ErrInvalidRequest, id)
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
