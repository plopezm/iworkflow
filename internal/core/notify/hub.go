// Package notify is a tiny in-process broadcast of named notices and toasts. A module publishes that something
// changed and the live page stream tells every open page to refetch it; a notice carries no data.
//
// To add a notice: publish its name with Hub.Publish from the module that owns the change, and make
// the view that shows it listen with hx-trigger="sse:<name>, sse:reset". The page stream forwards
// every published name as an SSE event of the same name; "reset" covers the notices missed while the
// stream was down.
//
// A toast is the other kind: it carries its text, every one is delivered (none is coalesced), and the page
// stream sends it as a "toast" event whose data is the rendered toast the page appends to its toast stack.
package notify

import "sync"

// maxPendingToasts bounds the toasts a stalled subscriber keeps: the oldest are dropped first.
const maxPendingToasts = 20

// Hub fans a published notice out to every subscriber. The zero value is not usable; use NewHub.
type Hub struct {
	mu   sync.Mutex
	subs map[*Subscription]struct{}
	// seq numbers the toasts, so each one has an id of its own on the page.
	seq uint64
}

// Toast is a message shown to every open page. Seq is unique within the hub.
type Toast struct {
	Seq  uint64
	Text string
}

// NewHub builds an empty hub.
func NewHub() *Hub {
	return &Hub{subs: make(map[*Subscription]struct{})}
}

// Subscription is one observer. Notices are idempotent ("refetch"), so repeated ones of the same name
// coalesce: the pending set holds each name once, which bounds memory and never loses a distinct name.
type Subscription struct {
	mu      sync.Mutex
	pending []string
	toasts  []Toast
	ready   chan struct{}
}

// Ready signals that Drain has notices. It never closes; stop reading when you call Cancel.
func (s *Subscription) Ready() <-chan struct{} { return s.ready }

// Drain returns the pending notice names in publication order and clears them.
func (s *Subscription) Drain() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := s.pending
	s.pending = nil
	return names
}

// DrainToasts returns the pending toasts in publication order and clears them.
func (s *Subscription) DrainToasts() []Toast {
	s.mu.Lock()
	defer s.mu.Unlock()
	toasts := s.toasts
	s.toasts = nil
	return toasts
}

func (s *Subscription) pushToast(toast Toast) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.toasts) == maxPendingToasts {
		s.toasts = s.toasts[1:]
	}
	s.toasts = append(s.toasts, toast)
	s.signal()
}

func (s *Subscription) signal() {
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *Subscription) push(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, queued := range s.pending {
		if queued == name {
			return
		}
	}
	s.pending = append(s.pending, name)
	s.signal()
}

// Publish sends name to every subscriber without blocking. A nil hub ignores it.
func (h *Hub) Publish(name string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs {
		sub.push(name)
	}
}

// ShowToast sends a toast to every subscriber without blocking. A nil hub ignores it. It satisfies the
// toaster port of the tasks module.
func (h *Hub) ShowToast(text string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	toast := Toast{Seq: h.seq, Text: text}
	for sub := range h.subs {
		sub.pushToast(toast)
	}
}

// Subscribe registers an observer and returns it with the function that ends the subscription.
func (h *Hub) Subscribe() (*Subscription, func()) {
	sub := &Subscription{ready: make(chan struct{}, 1)}
	if h == nil {
		return sub, func() {}
	}
	h.mu.Lock()
	h.subs[sub] = struct{}{}
	h.mu.Unlock()
	return sub, func() {
		h.mu.Lock()
		delete(h.subs, sub)
		h.mu.Unlock()
	}
}
