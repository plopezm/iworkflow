package tools

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
)

// maxEscrows bounds the requests that wait for an answer. A dropped entry is a request that asks again: nothing is granted by
// the drop.
const maxEscrows int = 256

// maxApprovedHops bounds the redirects one escrow remembers. A redirect beyond it is not remembered, so the request asks for it
// again: the bound fails closed.
const maxApprovedHops int = 16

// escrow is a request that was sent, went through redirects its user approved, and stopped at one that needs its own answer.
// Its answers wait here, not in the store, and they are usable only by the same request (the escrow is keyed by it).
type escrow struct {
	// approved holds one entry per answer the request was given for a redirect target, in order. A retry passes them again
	// without a new claim: they were approved for this request, and the retry is that same request.
	approved []string
	// pending is the redirect the request stopped at. A retry claims its answer before it sends anything.
	pending string
	// topOnce says the request's own first address was allowed once, and that answer is held by this escrow.
	topOnce bool
}

// escrowBook holds the escrows of one web tool. It is in memory: after a restart a request asks again, which fails closed.
type escrowBook struct {
	mu      sync.Mutex
	entries map[string]escrow
	order   []string
}

func newEscrowBook() *escrowBook {
	return &escrowBook{entries: map[string]escrow{}}
}

// take reads an escrow and removes it in one step, under the lock: of several retries at once, only one gets it. The others
// find nothing and ask again. A retry that cannot use the escrow puts it back with put.
func (b *escrowBook) take(key string) (escrow, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	if !ok {
		return escrow{}, false
	}
	delete(b.entries, key)
	for i, k := range b.order {
		if k == key {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
	return e, true
}

// put stores an escrow, and drops the oldest one when the book is full.
func (b *escrowBook) put(key string, e escrow) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.entries[key]; !ok {
		b.order = append(b.order, key)
		if len(b.order) > maxEscrows {
			delete(b.entries, b.order[0])
			b.order = b.order[1:]
		}
	}
	b.entries[key] = e
}

// exchange is one request of a web tool, from its first check to its answer. A one-time answer that the request spends is spent
// before anything is sent (see guard.AuthorizeClaim). It is held back only as an escrow, when the request stops at a redirect
// that needs its own answer; any other end (an answer, a dropped connection, a refusal) keeps it spent.
type exchange struct {
	gate  webGate
	botID string
	// key identifies the request in the escrow book; empty when the request is not gated.
	key string
	// spent says the request's own first address was allowed once and that answer is spent by this exchange.
	spent bool
	// approved are the redirect targets this request passed on an answer, in order.
	approved []string
	// preclaimed is the redirect whose answer was claimed before the first address was sent again. preclaimedOnce says that
	// claim consumed a one-time answer; a permanent answer is never remembered in approved, so a revocation is honoured.
	preclaimed     string
	preclaimedOnce bool
	// usedNow holds one entry per redirect this send already passed. An answer covers one use: a page that redirects to itself
	// asks again rather than being followed on an answer that was spent.
	usedNow []string
	// stopped says the request stopped at a redirect that needs an answer: its escrow is kept.
	stopped bool
}

// begin checks the first send of a request. It returns whether the conversation has read web content. A retry of an escrowed
// request takes the escrow, then claims the answer of its newest redirect; when that answer is not given, nothing is sent and
// the escrow is put back.
func (g webGate) begin(ctx context.Context, botID string, method string, target *url.URL, detail requestDetail) (*exchange, bool, error) {
	x := &exchange{gate: g, botID: botID}
	scope, ok := application.RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return x, false, nil
	}
	authTarget := guard.HTTPRequestTarget(method, target.String(), detail.accept, detail.contentType, detail.body)
	x.key = botID + "\x00" + scope.SessionID + "\x00" + authTarget
	if writesData(method) {
		marked, claimed, err := g.check(ctx, botID, method, target, detail, false)
		x.spent = claimed
		return x, marked, err
	}
	e, hasEscrow := g.escrows.take(x.key)
	if !hasEscrow {
		marked, claimed, err := g.check(ctx, botID, method, target, detail, false)
		x.spent = claimed
		return x, marked, err
	}
	// The first address is checked first; a once answer held by the escrow is not claimed again. Nothing is consumed on
	// the way to a refusal, so the escrow is put back intact.
	marked, _, err := g.check(ctx, botID, method, target, detail, e.topOnce)
	if err != nil {
		g.escrows.put(x.key, e)
		return x, marked, err
	}
	claimed, err := g.guard.AuthorizeClaim(ctx, hopRequest(botID, e.pending))
	if err != nil {
		g.escrows.put(x.key, e)
		return x, true, writeDenial(err, method+" "+target.String())
	}
	x.spent = e.topOnce
	x.approved = slices.Clone(e.approved)
	x.preclaimed = e.pending
	x.preclaimedOnce = claimed
	return x, marked, nil
}

// hop decides one redirect of the request before it is followed. A redirect already passed on an answer of this request is
// followed without a new claim. A redirect that needs an answer stops the request: the escrow keeps the answers given so far
// and the redirect it stopped at.
func (x *exchange) hop(ctx context.Context, req *http.Request, detail requestDetail) error {
	authTarget := guard.HTTPRequestTarget(req.Method, req.URL.String(), detail.accept, detail.contentType, detail.body)
	if x.preclaimed != "" && authTarget == x.preclaimed {
		x.preclaimed = ""
		if x.preclaimedOnce {
			x.remember(authTarget)
		}
		x.usedNow = append(x.usedNow, authTarget)
		return nil
	}
	if count(x.approved, authTarget) > count(x.usedNow, authTarget) {
		x.usedNow = append(x.usedNow, authTarget)
		return nil
	}
	_, claimed, err := x.gate.check(ctx, x.botID, req.Method, req.URL, detail, false)
	if err != nil {
		if x.key != "" && (x.spent || len(x.approved) > 0) && isPermissionRequired(err) {
			x.gate.escrows.put(x.key, escrow{approved: slices.Clone(x.approved), pending: authTarget, topOnce: x.spent})
			x.stopped = true
		}
		return err
	}
	if claimed {
		x.remember(authTarget)
	}
	x.usedNow = append(x.usedNow, authTarget)
	return nil
}

// remember records one answer the request was given for a redirect, up to the bound.
func (x *exchange) remember(authTarget string) {
	if len(x.approved) >= maxApprovedHops {
		return
	}
	x.approved = append(x.approved, authTarget)
}

// count returns how many entries of list name the target.
func count(list []string, target string) int {
	n := 0
	for _, entry := range list {
		if entry == target {
			n++
		}
	}
	return n
}

// hopRequest is the guard request for a redirect target.
func hopRequest(botID string, target string) guard.Request {
	return guard.Request{Actor: botID, Action: guard.ActionHTTPRequest, Target: target}
}

// isPermissionRequired reports whether the error asks the user for a permission.
func isPermissionRequired(err error) bool {
	var required *guard.PermissionRequiredError
	return errors.As(err, &required)
}
