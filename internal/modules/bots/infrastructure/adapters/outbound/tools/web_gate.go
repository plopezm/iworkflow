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
// needs it. Permission is bound to the method, the exact URL and, for an http request, the body and headers (see
// guard.HTTPRequestTarget). A call outside any conversation has no mark, so it is not gated: the tools run only inside a
// conversation, and the run sets it.
type webGate struct {
	guard   *guard.Guard
	state   WebState
	escrows *escrowBook
}

// requestDetail is what a request sends beyond its method and URL. A one-time answer covers all of it: the Accept and
// Content-Type values, and the body (see guard.HTTPRequestTarget). A header that is not sent is an empty value.
type requestDetail struct {
	accept      string
	contentType string
	body        *string
}

// check decides one request before it is sent. It returns whether the conversation has read web content, and whether this
// call claimed a one-time answer. covered says the answer is already held by an escrow of the request, so nothing is claimed.
// An error means the request must not be sent yet; a check that cannot be made refuses it.
func (g webGate) check(ctx context.Context, botID string, method string, target *url.URL, detail requestDetail, covered bool) (bool, bool, error) {
	scope, ok := application.RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return false, false, nil
	}
	request := method + " " + target.String()
	marked, err := g.state.Marked(ctx, botID, scope.SessionID)
	if err != nil {
		return false, false, refusal{message: fmt.Sprintf("%s was not sent: the conversation cannot be checked", request), cause: err}
	}
	if !marked {
		return false, false, nil
	}
	if !writesData(method) {
		canonical, ok := models.WebAddress(target.String())
		if !ok {
			return true, false, refusal{message: fmt.Sprintf("%s was not sent: its address is not a web address", request)}
		}
		seen, err := g.state.Seen(ctx, botID, scope.SessionID, canonical)
		if err != nil {
			return true, false, refusal{message: fmt.Sprintf("%s was not sent: the addresses seen by the conversation cannot be checked", request), cause: err}
		}
		if seen {
			return true, false, nil
		}
	}
	if covered {
		return true, false, nil
	}
	authTarget := guard.HTTPRequestTarget(method, target.String(), detail.accept, detail.contentType, detail.body)
	claimed, err := g.guard.AuthorizeClaim(ctx, hopRequest(botID, authTarget))
	if err != nil {
		return true, false, writeDenial(err, request)
	}
	return true, claimed, nil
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
