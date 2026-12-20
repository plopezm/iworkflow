package irelay

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"iworkflow/internal/core/relayproto"
)

const (
	// eventBuffer is how many events a subscriber may hold before the hub drops the next ones for it.
	eventBuffer int = 64

	// dropLogInterval is the least time between two log lines about dropped events. The drops in between are counted in
	// the next line, so a stalled master cannot flood the node's log.
	dropLogInterval time.Duration = 10 * time.Second

	// eventWriteTimeout bounds one write of the event stream. A master that stops reading past it loses its stream.
	eventWriteTimeout time.Duration = 20 * time.Second
)

// EventHub fans the events of the node out to the streams of the master, and is the one place the node's producers
// publish into. Publish never blocks: a subscriber that does not keep up loses the events that do not fit, which are
// counted in Dropped and show up to the master as a gap in the sequence numbers. A stalled master must not stall the
// agent whose hook produced the event. Publish never logs either: the stream that observes a drop writes the line, so a
// slow log sink cannot hold up a producer.
type EventHub struct {
	logger       *slog.Logger
	heartbeat    time.Duration
	writeTimeout time.Duration
	mu           sync.Mutex
	subs         map[chan relayproto.Event]struct{}
	seq          uint64
	dropped      atomic.Int64

	// logMu guards the drop state below. It is never held while the logger runs.
	logMu         sync.Mutex
	lastLog       time.Time
	pending       int64
	pendingSeq    uint64
	pendingReason string
}

// NewEventHub returns a hub with no subscriber. The logger reports the events the node drops.
func NewEventHub(logger *slog.Logger) *EventHub {
	if logger == nil {
		logger = slog.Default()
	}
	return &EventHub{
		logger:       logger,
		heartbeat:    relayproto.EventHeartbeat,
		writeTimeout: eventWriteTimeout,
		subs:         map[chan relayproto.Event]struct{}{},
	}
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

// Publish numbers the event and delivers it to every subscriber that has room for it, and never waits for one. The
// drops are recorded after the lock is released.
func (h *EventHub) Publish(event relayproto.Event) {
	h.mu.Lock()
	h.seq++
	event.Seq = h.seq
	var missed int64
	for ch := range h.subs {
		select {
		case ch <- event:
		default:
			missed++
		}
	}
	h.mu.Unlock()
	if missed > 0 {
		h.noteDrop(event.Seq, "a subscriber is not keeping up", missed)
	}
}

// Subscribers returns how many streams are subscribed now.
func (h *EventHub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Dropped returns how many events were not delivered because a subscriber had no room, or because they could not be
// framed (too large, or a payload that is not JSON).
func (h *EventHub) Dropped() int64 {
	return h.dropped.Load()
}

// noteDrop counts n events the node did not deliver. It only records them; flushDropLog writes the line.
func (h *EventHub) noteDrop(seq uint64, reason string, n int64) {
	h.dropped.Add(n)
	h.logMu.Lock()
	defer h.logMu.Unlock()
	h.pending += n
	h.pendingSeq = seq
	h.pendingReason = reason
}

// flushDropLog logs the drops recorded since the last line, at most once per dropLogInterval; the drops in between are
// counted in the next line. The line is written after the lock is released, so a slow sink stalls only the stream that
// flushes.
func (h *EventHub) flushDropLog() {
	h.logMu.Lock()
	if h.pending == 0 || (!h.lastLog.IsZero() && time.Since(h.lastLog) < dropLogInterval) {
		h.logMu.Unlock()
		return
	}
	pending, seq, reason := h.pending, h.pendingSeq, h.pendingReason
	h.pending = 0
	h.lastLog = time.Now()
	h.logMu.Unlock()
	h.logger.Warn("relay events dropped", "seq", seq, "reason", reason,
		"dropped_since_last_log", pending, "dropped_total", h.dropped.Load())
}

// serve is the event stream of one master: it subscribes, answers 200, and then sends each event as one frame until the
// master closes the stream.
func (h *EventHub) serve(w http.ResponseWriter, r *http.Request) {
	events, cancel := h.Subscribe()
	defer cancel()
	defer h.flushDropLog()
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex() //nolint:errcheck // HTTP/2 is always full duplex
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	if err := h.armWriteDeadline(rc); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}
	heartbeat := time.NewTicker(h.heartbeat)
	defer heartbeat.Stop()
	for {
		h.flushDropLog()
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if err := h.writeFrame(rc, w, relayproto.FrameHeartbeat, nil); err != nil {
				return
			}
		case event := <-events:
			if err := h.forward(rc, w, event); err != nil {
				return
			}
		}
	}
}

// forward sends one event as a frame. An event that cannot be framed is counted as dropped and skipped, so the stream
// goes on; a failed write ends the stream.
func (h *EventHub) forward(rc *http.ResponseController, w http.ResponseWriter, event relayproto.Event) error {
	payload, err := json.Marshal(event)
	if err != nil {
		h.noteDrop(event.Seq, "the event does not encode as JSON", 1)
		return nil
	}
	if len(payload) > relayproto.MaxFramePayload {
		h.noteDrop(event.Seq, "the event is larger than one frame", 1)
		return nil
	}
	return h.writeFrame(rc, w, relayproto.FrameEvent, payload)
}

// writeFrame writes one frame and flushes it, under the write deadline: a master that stopped reading ends the stream
// with an error instead of holding the node's writer.
func (h *EventHub) writeFrame(rc *http.ResponseController, w http.ResponseWriter, kind relayproto.FrameKind, payload []byte) error {
	if err := h.armWriteDeadline(rc); err != nil {
		return err
	}
	if err := relayproto.WriteFrame(w, kind, payload); err != nil {
		return fmt.Errorf("write the event stream: %w", err)
	}
	if err := rc.Flush(); err != nil {
		return fmt.Errorf("flush the event stream: %w", err)
	}
	return nil
}

// armWriteDeadline starts the write deadline of the next write of the stream.
func (h *EventHub) armWriteDeadline(rc *http.ResponseController) error {
	if err := rc.SetWriteDeadline(time.Now().Add(h.writeTimeout)); err != nil {
		return fmt.Errorf("set the event write deadline: %w", err)
	}
	return nil
}
