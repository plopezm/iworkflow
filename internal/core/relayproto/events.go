package relayproto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// EventsPath opens the event stream of a node: the node sends one FrameEvent per event it has, for as long as the master
// keeps the stream open. The events are the hooks and notifications of the agents that run on the node (S11).
const EventsPath string = BasePath + "/events"

// EventHeartbeat is how often a node sends a FrameHeartbeat on an event stream that has no event to send, so the master
// can tell a quiet node from a dead one.
const EventHeartbeat time.Duration = 15 * time.Second

// EventIdleTimeout is how long the master waits for anything on an event stream, a heartbeat included, before it treats
// the node as gone. It is a few heartbeats long, so one lost heartbeat does not end the stream.
const EventIdleTimeout time.Duration = 3 * EventHeartbeat

// ErrEventStreamIdle reports that the node sent nothing for the idle time: it is gone or stalled, not merely quiet.
var ErrEventStreamIdle error = errors.New("the node sent nothing on its event stream")

// Event is one hook or notification of an agent running on a node. Seq numbers the events of the node, Kind names what
// happened (for example "hook" or "notification"), Task is the workspace-relative folder of the task worktree it belongs
// to, and Payload is the event as the agent sent it, which the master decodes.
type Event struct {
	// Seq numbers the events of one node in the order they were published. A gap in the numbers is an event the node did
	// not deliver, for example one dropped because the stream was slow or the event was too large.
	Seq     uint64          `json:"seq"`
	Kind    string          `json:"kind"`
	Task    string          `json:"task"`
	Payload json.RawMessage `json:"payload"`
	// Missed is how many events the node did not deliver just before this one. The master sets it while it reads the
	// stream; the node never sends it.
	Missed uint64 `json:"-"`
}

// EventStream is the master side of an event stream: Next returns the events in the order the node sent them.
type EventStream struct {
	body    io.ReadCloser
	idle    time.Duration
	last    uint64
	expired atomic.Bool
}

// OpenEvents opens the event stream of a node. It returns once the node has subscribed, so every event published after
// the call returns is delivered. The stream fails with ErrEventStreamIdle when the node sends nothing for idle.
func OpenEvents(ctx context.Context, client *http.Client, baseURL string, idle time.Duration) (*EventStream, error) {
	if idle <= 0 {
		return nil, fmt.Errorf("the event idle time must be positive, got %s", idle)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+EventsPath, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build the event request: %w", err)
	}
	req.Header.Set(versionHeader, strconv.Itoa(ProtocolVersion))
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("open the event stream: %w", err)
	}
	if resp.ProtoMajor != 2 {
		_ = resp.Body.Close()
		return nil, ErrNotHTTP2
	}
	if resp.StatusCode != http.StatusOK {
		err := remoteError(resp)
		_ = resp.Body.Close()
		return nil, err
	}
	return &EventStream{body: resp.Body, idle: idle}, nil
}

// Next returns the next event. Heartbeats are consumed here, so they only keep the stream alive. It returns io.EOF when
// the node ends the stream, io.ErrUnexpectedEOF when the stream ends inside a frame, and ErrEventStreamIdle when the node
// goes quiet for longer than the idle time.
func (s *EventStream) Next() (Event, error) {
	for {
		frame, err := s.readFrame()
		if err != nil {
			return Event{}, err //nolint:wrapcheck // io.EOF is the clean end of the stream, the caller checks it
		}
		if frame.Kind == FrameHeartbeat {
			continue
		}
		if frame.Kind != FrameEvent {
			return Event{}, fmt.Errorf("%w: frame kind %d on an event stream", ErrBadStreamFrame, frame.Kind)
		}
		var event Event
		if err := json.Unmarshal(frame.Payload, &event); err != nil {
			return Event{}, fmt.Errorf("decode an event: %w", err)
		}
		if s.last != 0 && event.Seq > s.last+1 {
			event.Missed = event.Seq - s.last - 1
		}
		s.last = event.Seq
		return event, nil
	}
}

// readFrame reads the next frame, or fails with ErrEventStreamIdle when the idle time passes first. The timer is armed
// for each frame, so every heartbeat or event starts the wait again. When the timer fires it closes the body, which
// unblocks the read.
func (s *EventStream) readFrame() (Frame, error) {
	timer := time.AfterFunc(s.idle, func() {
		s.expired.Store(true)
		_ = s.body.Close()
	})
	defer timer.Stop()
	frame, err := ReadFrame(s.body)
	if err != nil && s.expired.Load() {
		return Frame{}, ErrEventStreamIdle
	}
	return frame, err
}

// Close ends the stream on the master side. The node releases its subscription when it sees the end.
func (s *EventStream) Close() error {
	if err := s.body.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		return fmt.Errorf("close the event stream: %w", err)
	}
	return nil
}
