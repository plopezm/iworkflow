package persistence

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// maxDecidedRequests is how many decided requests the store keeps; open ones are never dropped. It matches the in-memory
// store of the guard, so a dropped request is asked again instead of granted.
const maxDecidedRequests = 1024

// PermissionStore is the persistent guard.PermissionStore of the bots. Grants and requests live in the main database,
// so a grant the user gives survives a restart and an open request is still listed after it. Consume and Resolve are
// atomic: a one-time grant is removed by exactly one caller, and a request is decided once.
type PermissionStore struct {
	db      *sql.DB
	queries *gen.Queries
	clock   guard.Clock
	ids     guard.IDGenerator
}

var _ guard.PermissionStore = (*PermissionStore)(nil)

// NewPermissionStore builds the store on an open database. It fails when the clock or the id generator is nil.
func NewPermissionStore(db *sql.DB, clock guard.Clock, ids guard.IDGenerator) (*PermissionStore, error) {
	if clock == nil || ids == nil {
		return nil, fmt.Errorf("permission store needs a clock and an id generator")
	}
	return &PermissionStore{db: db, queries: gen.New(db), clock: clock, ids: ids}, nil
}

// Find implements guard.PermissionStore. A permanent grant is preferred over a one-time one.
func (s *PermissionStore) Find(ctx context.Context, actor string, action guard.Action, target string) (guard.Grant, bool, error) {
	rows, err := s.queries.ListGrantsOfActorAction(ctx, gen.ListGrantsOfActorActionParams{Actor: actor, Action: string(action)})
	if err != nil {
		return guard.Grant{}, false, fmt.Errorf("list grants: %w", err)
	}
	var best guard.Grant
	found := false
	for _, row := range rows {
		grant := grantFromRow(row)
		if !guard.Covers(action, grant.Target, target) {
			continue
		}
		if !found || (best.Once && !grant.Once) {
			best = grant
			found = true
		}
	}
	return best, found, nil
}

// Save implements guard.PermissionStore. The grant is validated before it is stored.
func (s *PermissionStore) Save(ctx context.Context, grant guard.Grant) error {
	if err := validateGrant(grant); err != nil {
		return err
	}
	return s.insertGrant(ctx, s.queries, grant)
}

func (s *PermissionStore) insertGrant(ctx context.Context, q *gen.Queries, grant guard.Grant) error {
	err := q.InsertGrant(ctx, gen.InsertGrantParams{
		ID: grant.ID, Actor: grant.Actor, Action: string(grant.Action), Target: grant.Target,
		Once: boolInt(grant.Once), DecidedBy: grant.DecidedBy, CreatedAt: grant.CreatedAt.UnixNano(),
	})
	if err != nil {
		return fmt.Errorf("store grant %s: %w", grant.ID, err)
	}
	return nil
}

// Consume implements guard.PermissionStore. Only a one-time grant is removed, and only the caller that removed it gets true.
func (s *PermissionStore) Consume(ctx context.Context, grantID string) (bool, error) {
	n, err := s.queries.DeleteOnceGrant(ctx, grantID)
	if err != nil {
		return false, fmt.Errorf("consume grant: %w", err)
	}
	return n == 1, nil
}

// Pending implements guard.PermissionStore. It returns the most recent request for exactly the key, open or decided.
func (s *PermissionStore) Pending(ctx context.Context, actor string, action guard.Action, target string) (guard.PendingRequest, bool, error) {
	row, err := s.queries.LatestRequestForKey(ctx, gen.LatestRequestForKeyParams{Actor: actor, Action: string(action), Target: target})
	if errors.Is(err, sql.ErrNoRows) {
		return guard.PendingRequest{}, false, nil
	}
	if err != nil {
		return guard.PendingRequest{}, false, fmt.Errorf("latest request: %w", err)
	}
	return pendingFromRow(row), true, nil
}

// RequestPermission implements guard.PermissionStore. An open request for the same key is returned instead of a new one.
func (s *PermissionStore) RequestPermission(ctx context.Context, req guard.Request) (guard.PendingID, error) {
	if err := validateRequest(req); err != nil {
		return "", err
	}
	var id guard.PendingID
	err := s.inTx(ctx, func(q *gen.Queries) error {
		open, err := q.OpenRequestForKey(ctx, gen.OpenRequestForKeyParams{Actor: req.Actor, Action: string(req.Action), Target: req.Target})
		if err == nil {
			id = guard.PendingID(open.ID)
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("open request: %w", err)
		}
		newID := s.ids.NewID()
		if newID == "" {
			return fmt.Errorf("%w: generated pending id is empty", guard.ErrInvalidRequest)
		}
		if err := q.PruneDecidedRequestsForKey(ctx, gen.PruneDecidedRequestsForKeyParams{Actor: req.Actor, Action: string(req.Action), Target: req.Target}); err != nil {
			return fmt.Errorf("prune decided requests: %w", err)
		}
		if err := q.InsertRequest(ctx, gen.InsertRequestParams{ID: newID, Actor: req.Actor, Action: string(req.Action), Target: req.Target, CreatedAt: s.clock.Now().UnixNano()}); err != nil {
			return fmt.Errorf("insert request: %w", err)
		}
		if err := q.PruneDecidedRequestsOverCap(ctx, maxDecidedRequests); err != nil {
			return fmt.Errorf("cap decided requests: %w", err)
		}
		id = guard.PendingID(newID)
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Lookup implements guard.PermissionStore. It returns the request with id, open or decided.
func (s *PermissionStore) Lookup(ctx context.Context, id guard.PendingID) (guard.PendingRequest, error) {
	row, err := s.queries.GetRequest(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return guard.PendingRequest{}, guard.ErrPendingNotFound
	}
	if err != nil {
		return guard.PendingRequest{}, fmt.Errorf("get request: %w", err)
	}
	return pendingFromRow(row), nil
}

// Resolve implements guard.PermissionStore. An allow decision creates its grant in the same transaction. A request that
// is not open is refused; a request that was pruned is ErrPendingNotFound.
func (s *PermissionStore) Resolve(ctx context.Context, id guard.PendingID, decision guard.Decision, decidedBy string) (guard.PendingRequest, error) {
	if decision != guard.DecisionAllowOnce && decision != guard.DecisionAllowAlways && decision != guard.DecisionDeny {
		return guard.PendingRequest{}, fmt.Errorf("%w: unknown decision %q", guard.ErrInvalidRequest, decision)
	}
	var resolved guard.PendingRequest
	err := s.inTx(ctx, func(q *gen.Queries) error {
		row, err := q.GetRequest(ctx, string(id))
		if errors.Is(err, sql.ErrNoRows) {
			return guard.ErrPendingNotFound
		}
		if err != nil {
			return fmt.Errorf("get request: %w", err)
		}
		if row.Decision != "" {
			return guard.ErrAlreadyDecided
		}
		now := s.clock.Now()
		pending := pendingFromRow(row)
		if decision == guard.DecisionAllowOnce || decision == guard.DecisionAllowAlways {
			grant := guard.Grant{
				ID: s.ids.NewID(), Actor: pending.Request.Actor, Action: pending.Request.Action,
				Target: guard.GrantTargetFor(pending.Request.Action, decision, pending.Request.Target),
				Once:   decision == guard.DecisionAllowOnce, DecidedBy: decidedBy, CreatedAt: now,
			}
			if grant.ID == "" {
				return fmt.Errorf("%w: generated grant id is empty", guard.ErrInvalidRequest)
			}
			if err := validateGrant(grant); err != nil {
				return fmt.Errorf("create grant from decision: %w", err)
			}
			if err := s.insertGrant(ctx, q, grant); err != nil {
				return err
			}
		}
		n, err := q.ResolveRequest(ctx, gen.ResolveRequestParams{Decision: string(decision), DecidedBy: decidedBy, DecidedAt: now.UnixNano(), ID: string(id)})
		if err != nil {
			return fmt.Errorf("resolve request: %w", err)
		}
		if n != 1 {
			return guard.ErrAlreadyDecided
		}
		pending.Decision = decision
		pending.DecidedBy = decidedBy
		pending.DecidedAt = now
		resolved = pending
		return nil
	})
	if err != nil {
		return guard.PendingRequest{}, err
	}
	return resolved, nil
}

// ListOpen returns the requests awaiting the user, oldest first.
func (s *PermissionStore) ListOpen(ctx context.Context, limit int) ([]guard.PendingRequest, error) {
	rows, err := s.queries.ListOpenRequests(ctx, int64(clampLimit(limit)))
	if err != nil {
		return nil, fmt.Errorf("list open requests: %w", err)
	}
	return pendingList(rows), nil
}

// ListDecided returns the decided requests, newest first.
func (s *PermissionStore) ListDecided(ctx context.Context, limit int) ([]guard.PendingRequest, error) {
	rows, err := s.queries.ListDecidedRequests(ctx, int64(clampLimit(limit)))
	if err != nil {
		return nil, fmt.Errorf("list decided requests: %w", err)
	}
	return pendingList(rows), nil
}

// ListGrants returns the grants, newest first. A limit of zero or less lists every grant: a grant that is not listed cannot
// be revoked, so the list is never capped.
func (s *PermissionStore) ListGrants(ctx context.Context, limit int) ([]guard.Grant, error) {
	rows, err := s.queries.ListGrants(ctx, grantLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	grants := make([]guard.Grant, 0, len(rows))
	for _, row := range rows {
		grants = append(grants, grantFromRow(row))
	}
	return grants, nil
}

// LookupGrant implements guard.PermissionStore. It fails with guard.ErrGrantNotFound when no grant has the id.
func (s *PermissionStore) LookupGrant(ctx context.Context, id string) (guard.Grant, error) {
	row, err := s.queries.GetGrant(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return guard.Grant{}, guard.ErrGrantNotFound
	}
	if err != nil {
		return guard.Grant{}, fmt.Errorf("get grant: %w", err)
	}
	return grantFromRow(row), nil
}

// RevokeGrant removes a grant. It reports false when the grant does not exist.
func (s *PermissionStore) RevokeGrant(ctx context.Context, grantID string) (bool, error) {
	n, err := s.queries.DeleteGrant(ctx, grantID)
	if err != nil {
		return false, fmt.Errorf("revoke grant: %w", err)
	}
	return n == 1, nil
}

// inTx runs fn in one transaction, so a request and its grant are stored together or not at all. The transaction takes
// the database's write lock when it begins (BEGIN IMMEDIATE): writers queue on the lock. A deferred transaction reads
// first and writes later, and when another writer committed in between, the upgrade fails at once with SQLITE_BUSY,
// which the busy timeout does not retry. fn does database calls only: nothing waits on the network while the lock is held.
func (s *PermissionStore) inTx(ctx context.Context, fn func(q *gen.Queries) error) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open permission connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close permission connection: %w", closeErr)
		}
	}()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin permission transaction: %w", err)
	}
	if err = fn(gen.New(conn)); err != nil {
		rollbackPermission(ctx, conn)
		return err
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		rollbackPermission(ctx, conn)
		return fmt.Errorf("commit permission transaction: %w", err)
	}
	return nil
}

// rollbackPermission ends the open transaction after fn failed; that failure is the one reported. The context is detached
// from cancellation, so a cancelled call still rolls back. When the rollback fails too, the connection is discarded, so the
// pool never hands out one still inside a transaction.
func rollbackPermission(ctx context.Context, conn *sql.Conn) {
	if _, err := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn }) // discards the connection; its error is the rollback's
	}
}

// grantLimit is the SQL limit of a grant listing. SQLite reads a negative limit as no limit, which lists every grant.
func grantLimit(limit int) int64 {
	if limit <= 0 {
		return -1
	}
	return int64(limit)
}

func clampLimit(limit int) int {
	if limit <= 0 || limit > maxDecidedRequests {
		return maxDecidedRequests
	}
	return limit
}

func timeOf(nanos int64) time.Time {
	if nanos == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanos).UTC()
}

func grantFromRow(row gen.BotPermissionGrant) guard.Grant {
	return guard.Grant{
		ID: row.ID, Actor: row.Actor, Action: guard.Action(row.Action), Target: row.Target,
		Once: row.Once == 1, DecidedBy: row.DecidedBy, CreatedAt: timeOf(row.CreatedAt),
	}
}

func pendingFromRow(row gen.BotPermissionRequest) guard.PendingRequest {
	return guard.PendingRequest{
		ID:        guard.PendingID(row.ID),
		Request:   guard.Request{Actor: row.Actor, Action: guard.Action(row.Action), Target: row.Target},
		Decision:  guard.Decision(row.Decision),
		DecidedBy: row.DecidedBy,
		CreatedAt: timeOf(row.CreatedAt),
		DecidedAt: timeOf(row.DecidedAt),
	}
}

func pendingList(rows []gen.BotPermissionRequest) []guard.PendingRequest {
	out := make([]guard.PendingRequest, 0, len(rows))
	for _, row := range rows {
		out = append(out, pendingFromRow(row))
	}
	return out
}

// validateRequest mirrors the checks of the guard: an actor, a known action and a target without a NUL byte.
func validateRequest(req guard.Request) error {
	if strings.TrimSpace(req.Actor) == "" {
		return fmt.Errorf("%w: actor is empty", guard.ErrInvalidRequest)
	}
	if !validAction(req.Action) {
		return fmt.Errorf("%w: unknown action %q", guard.ErrInvalidRequest, req.Action)
	}
	if req.Target == "" || strings.ContainsRune(req.Target, 0) {
		return fmt.Errorf("%w: target is empty or contains a NUL byte", guard.ErrInvalidRequest)
	}
	return nil
}

// validateGrant mirrors the checks of the guard for a grant: an id, an actor, a known action, and a clean absolute path
// for the path actions (a grant never covers a relative or unclean path).
func validateGrant(g guard.Grant) error {
	if g.ID == "" || strings.TrimSpace(g.Actor) == "" || !validAction(g.Action) {
		return fmt.Errorf("%w: grant needs an id, an actor and a known action", guard.ErrInvalidRequest)
	}
	switch g.Action {
	case guard.ActionRead, guard.ActionWrite, guard.ActionEdit:
		if !filepath.IsAbs(g.Target) || filepath.Clean(g.Target) != g.Target {
			return fmt.Errorf("%w: path grant must be a clean absolute path", guard.ErrInvalidRequest)
		}
	default:
		if g.Target == "" || strings.ContainsRune(g.Target, 0) {
			return fmt.Errorf("%w: grant target is empty or contains a NUL byte", guard.ErrInvalidRequest)
		}
	}
	return nil
}

func validAction(a guard.Action) bool {
	switch a {
	case guard.ActionRead, guard.ActionWrite, guard.ActionEdit, guard.ActionExec, guard.ActionNet, guard.ActionHTTPRequest:
		return true
	}
	return false
}
