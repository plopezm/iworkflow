package tools

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
)

// maxEscrows bounds the redirects that wait for an answer. An entry that is dropped is a request that asks again: nothing is
// granted by the drop.
const maxEscrows int = 256

// escrow is the answer of a request that was sent and stopped at a redirect that needs its own answer. The answer is not
// returned to the store: it waits here, usable only through the redirect it was given for.
type escrow struct {
	// hopTarget is the guard target of the redirect the request stopped at, and hopURL its address.
	hopTarget string
	hopURL    string
	// preclaimed says the redirect's own answer was claimed before the first address was sent again.
	preclaimed bool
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

func (b *escrowBook) get(key string) (escrow, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	return e, ok
}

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

func (b *escrowBook) remove(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.entries[key]; !ok {
		return
	}
	delete(b.entries, key)
	for i, k := range b.order {
		if k == key {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
}

func (b *escrowBook) markPreclaimed(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e, ok := b.entries[key]; ok {
		e.preclaimed = true
		b.entries[key] = e
	}
}

// exchange is one request of a web tool, from its first check to its answer. The one-time answer that the request spent is
// spent before anything is sent (see guard.AuthorizeClaim). It is given back only as an escrow, when the request stops at a
// redirect that needs its own answer; any other end (an answer, a dropped connection, a refusal) keeps it spent.
type exchange struct {
	gate  webGate
	botID string
	// key identifies the request in the escrow book; empty when the request is not gated.
	key string
	// spent says this exchange holds a one-time answer that it may give back as an escrow.
	spent bool
	// preclaimed is the redirect target whose answer was claimed before the first address was sent again.
	preclaimed string
	// stopped says the request stopped at a redirect that needs an answer: its escrow must stay.
	stopped bool
}

// begin checks the first send of a request. It returns whether the conversation has read web content. An escrowed request
// claims the answer of its redirect first; when that answer is not given, nothing is sent.
func (g webGate) begin(ctx context.Context, botID string, method string, target *url.URL, detail requestDetail) (*exchange, bool, error) {
	x := &exchange{gate: g, botID: botID}
	scope, ok := application.RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return x, false, nil
	}
	authTarget := guard.HTTPRequestTarget(method, target.String(), detail.accept, detail.contentType, detail.body)
	x.key = botID + "\x00" + scope.SessionID + "\x00" + authTarget
	if e, ok := g.escrows.get(x.key); ok && !writesData(method) {
		hop := hopRequest(botID, e.hopTarget)
		if _, err := g.guard.AuthorizeClaim(ctx, hop); err != nil {
			return x, true, writeDenial(err, method+" "+target.String())
		}
		g.escrows.markPreclaimed(x.key)
		x.spent = true
		x.preclaimed = e.hopTarget
		return x, true, nil
	}
	marked, claimed, err := g.check(ctx, botID, method, target, detail)
	if err != nil {
		return x, marked, err
	}
	x.spent = claimed
	return x, marked, nil
}

// hop decides one redirect of the request before it is followed. A redirect whose answer was claimed before the request was
// sent again is followed without a second claim. A redirect that needs an answer stops the request and keeps the spent answer
// as an escrow for it.
func (x *exchange) hop(ctx context.Context, req *http.Request, detail requestDetail) error {
	authTarget := guard.HTTPRequestTarget(req.Method, req.URL.String(), detail.accept, detail.contentType, detail.body)
	if x.preclaimed != "" && authTarget == x.preclaimed {
		x.preclaimed = ""
		return nil
	}
	_, _, err := x.gate.check(ctx, x.botID, req.Method, req.URL, detail)
	if err != nil && x.spent && x.key != "" && isPermissionRequired(err) {
		x.gate.escrows.put(x.key, escrow{hopTarget: authTarget, hopURL: req.URL.String()})
		x.stopped = true
	}
	return err
}

// finish ends the request. Unless it stopped at a redirect that needs an answer, its escrow is dropped: the answer is spent.
func (x *exchange) finish() {
	if x.key == "" || x.stopped {
		return
	}
	x.gate.escrows.remove(x.key)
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
