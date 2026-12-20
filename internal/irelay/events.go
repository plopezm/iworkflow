package irelay

import (
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"

	"iworkflow/internal/core/relayproto"
)

// eventBuffer is how many events a subscriber may hold before the hub drops the next ones for it.
const eventBuffer int = 64

// EventHub fans the events of the node out to the streams of the master. Publish never blocks: a subscriber that does
// not keep up loses the events that do not fit, which are counted in Dropped. A stalled master must not stall the agent
// whose hook produced the event.
type EventHub struct {
	mu      sync.Mutex
	subs    map[chan relayproto.Event]struct{}
	dropped atomic.Int64
}

// NewEventHub returns a hub with no subscriber.
func NewEventHub() *EventHub {
	return &EventHub{subs: map[chan relayproto.Event]struct{}{}}
}

// Subscribe registers a subscriber and returns its channel and the function that ends the subscription. The channel is
// not closed by the hub: the reader stops on its own context.
func (h *EventHub) Subscribe() (<-chan relayproto.Event, func()) {
	ch := make(chan relayproto.Event, eventBuffer)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

// Publish delivers the event to every subscriber that has room for it, and never waits for one.
func (h *EventHub) Publish(event relayproto.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- event:
		default:
			h.dropped.Add(1)
		}
	}
}

// Subscribers returns how many streams are subscribed now.
func (h *EventHub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Dropped returns how many events were not delivered because a subscriber had no room, or because they were too large
// for one frame.
func (h *EventHub) Dropped() int64 {
	return h.dropped.Load()
}

// serve is the event stream of one master: it subscribes, answers 200, and then sends each event as one frame until the
// master closes the stream.
func (h *EventHub) serve(w http.ResponseWriter, r *http.Request) {
	events, cancel := h.Subscribe()
	defer cancel()
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex() //nolint:errcheck // HTTP/2 is always full duplex
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush() //nolint:errcheck // the peer may be gone; the stream ends on its own then
	for {
		select {
		case <-r.Context().Done():
			return
		case event := <-events:
			payload, err := json.Marshal(event)
			if err != nil || len(payload) > relayproto.MaxFramePayload {
				h.dropped.Add(1)
				continue
			}
			if err := relayproto.WriteFrame(w, relayproto.FrameEvent, payload); err != nil {
				return
			}
			_ = rc.Flush() //nolint:errcheck // the next write or the context reports a gone peer
		}
	}
}
