package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// WebState is what the web tools need of the conversations: whether one has read web content, and which addresses it has
// seen. The application's WebState satisfies it.
type WebState interface {
	// Marked reports whether the session has read web content.
	Marked(ctx context.Context, botID string, sessionID string) (bool, error)
	// Seen reports whether the session has seen the canonical address.
	Seen(ctx context.Context, botID string, sessionID string, url string) (bool, error)
	// RecordSeen records canonical addresses the session has seen.
	RecordSeen(ctx context.Context, botID string, sessionID string, urls []string) error
}

// webGate decides the requests of web_fetch and http_request. A request in a conversation that has read web content needs
// the user's permission unless it is a GET or HEAD to an address the conversation has seen; a data-changing request always
// needs it. Permission is bound to the method and the exact URL. A call outside any conversation has no mark, so it is not
// gated: the tools run only inside a conversation, and the run sets it.
type webGate struct {
	guard *guard.Guard
	state WebState
}

// requestDetail is what a request sends beyond its method and URL. A one-time answer covers all of it: the Accept and
// Content-Type values, and the body (see guard.HTTPRequestTarget). A header that is not sent is an empty value.
type requestDetail struct {
	accept      string
	contentType string
	body        *string
}

// holdSet collects the one-time grants that reads use, so they are consumed only once the reads are answered (see
// guard.AuthorizeHeld). A read that stops before its answer leaves them for the retry.
type holdSet struct {
	holds []*guard.Hold
}

// release consumes every grant the set holds.
func (h *holdSet) release(ctx context.Context) error {
	if h == nil {
		return nil
	}
	for _, hold := range h.holds {
		if err := hold.Release(ctx); err != nil {
			return fmt.Errorf("release the one-time grant: %w", err)
		}
	}
	h.holds = nil
	return nil
}

// check decides one request before it is sent. It returns whether the conversation has read web content, and an error
// when the request must not be sent yet. A check that cannot be made refuses the request. A read (not writesData) that
// passes with a one-time grant leaves it in holds, when holds is set; it is consumed once the read is answered.
func (g webGate) check(ctx context.Context, botID string, method string, target *url.URL, detail requestDetail, holds *holdSet) (bool, error) {
	scope, ok := application.RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return false, nil
	}
	request := method + " " + target.String()
	marked, err := g.state.Marked(ctx, botID, scope.SessionID)
	if err != nil {
		return false, refusal{message: fmt.Sprintf("%s was not sent: the conversation cannot be checked", request), cause: err}
	}
	if !marked {
		return false, nil
	}
	if !writesData(method) {
		canonical, ok := models.WebAddress(target.String())
		if !ok {
			return true, refusal{message: fmt.Sprintf("%s was not sent: its address is not a web address", request)}
		}
		seen, err := g.state.Seen(ctx, botID, scope.SessionID, canonical)
		if err != nil {
			return true, refusal{message: fmt.Sprintf("%s was not sent: the addresses seen by the conversation cannot be checked", request), cause: err}
		}
		if seen {
			return true, nil
		}
	}
	authTarget := guard.HTTPRequestTarget(method, target.String(), detail.accept, detail.contentType, detail.body)
	if !writesData(method) && holds != nil {
		hold, err := g.guard.AuthorizeHeld(ctx, guard.Request{Actor: botID, Action: guard.ActionHTTPRequest, Target: authTarget})
		if err != nil {
			return true, writeDenial(err, request)
		}
		if hold != nil {
			holds.holds = append(holds.holds, hold)
		}
		return true, nil
	}
	if err := g.guard.Authorize(ctx, guard.Request{Actor: botID, Action: guard.ActionHTTPRequest, Target: authTarget}); err != nil {
		return true, writeDenial(err, request)
	}
	return true, nil
}

// writesData reports whether a method changes data on the server: POST, PUT, PATCH or DELETE.
func writesData(method string) bool {
	return method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

// seenAddresses returns the canonical addresses of search results, for the session to have seen.
func seenAddresses(addresses []string) []string {
	var out []string
	for _, address := range addresses {
		if canonical, ok := models.WebAddress(address); ok {
			out = append(out, canonical)
		}
	}
	return out
}

// refusal is a request that was not sent. Its message is the one the model reads; the cause stays in the chain, so the
// pending request and the denial can still be matched.
type refusal struct {
	message string
	cause   error
}

// Error returns the message the model reads.
func (e refusal) Error() string { return e.message }

// Unwrap returns the cause, when there is one.
func (e refusal) Unwrap() error { return e.cause }

// writeDenial is the model-facing error for a request that was not allowed.
func writeDenial(err error, request string) error {
	var required *guard.PermissionRequiredError
	switch {
	case errors.As(err, &required):
		return refusal{message: fmt.Sprintf("%s was not sent: this conversation has read web content, so the user must allow this request first; they were asked (pending request %s); do not retry it in a loop", request, required.PendingID), cause: err}
	case errors.Is(err, guard.ErrDenied):
		return refusal{message: fmt.Sprintf("%s was not sent: the user refused it, or it cannot be asked; do not retry it", request), cause: err}
	default:
		return refusal{message: fmt.Sprintf("%s was not sent: its permission could not be checked", request), cause: err}
	}
}
