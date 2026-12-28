// Package transmit tells whether a send reached the wire. An HTTP client can fail before it writes a request (a refused
// connection, a failed TLS handshake), which leaves the send definitely not done, or after it wrote one (a reset, a
// timeout, a missing or unreadable reply), which leaves the outcome unknown. Only the second kind is reported as unknown.
package transmit

import (
	"context"
	"fmt"
	"net/http/httptrace"
	"sync"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
)

type trackerKey struct{}

// Tracker records whether the transport wrote a request made with the context it belongs to.
type Tracker struct {
	mu     sync.Mutex
	paused int
	sent   bool
}

// Track returns a context whose requests the returned Tracker follows.
func Track(ctx context.Context) (context.Context, *Tracker) {
	tracker := &Tracker{}
	trace := &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { tracker.wrote() },
	}
	ctx = httptrace.WithClientTrace(ctx, trace)
	return context.WithValue(ctx, trackerKey{}, tracker), tracker
}

// Pause stops the tracker of ctx from counting the requests written until the returned function is called. It is for
// work done on the way to the request that is not the request itself, such as a token refresh. Without a tracker it does nothing.
func Pause(ctx context.Context) (resume func()) {
	tracker, ok := ctx.Value(trackerKey{}).(*Tracker)
	if !ok {
		return func() {}
	}
	tracker.setPaused(1)
	return func() { tracker.setPaused(-1) }
}

// Sent reports whether a request of the tracker was written to the wire.
func (t *Tracker) Sent() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sent
}

func (t *Tracker) wrote() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.paused == 0 {
		t.sent = true
	}
}

func (t *Tracker) setPaused(delta int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.paused += delta
}

// Unknown is the error of a send that may have reached the provider. reason says what is missing; it never holds a body,
// a header or a secret. A stopped context keeps its cause, so callers can still test it.
func Unknown(ctx context.Context, reason string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %s: %w", cerrors.ErrSendOutcomeUnknown, reason, err)
	}
	return fmt.Errorf("%w: %s", cerrors.ErrSendOutcomeUnknown, reason)
}
