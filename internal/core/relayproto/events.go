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
)

// EventsPath opens the event stream of a node: the node sends one FrameEvent per event it has, for as long as the master
// keeps the stream open. The events are the hooks and notifications of the agents that run on the node (S11).
const EventsPath string = BasePath + "/events"

// Event is one hook or notification of an agent running on a node. Kind names what happened (for example "hook" or
// "notification"), Task is the workspace-relative folder of the task worktree it belongs to, and Payload is the event as
// the agent sent it, which the master decodes.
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
	body io.ReadCloser
	last uint64
}

// OpenEvents opens the event stream of a node. It returns once the node has subscribed, so every event published after
// the call returns is delivered.
func OpenEvents(ctx context.Context, client *http.Client, baseURL string) (*EventStream, error) {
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
	return &EventStream{body: resp.Body}, nil
}

// Next returns the next event. It returns io.EOF when the node ends the stream, and io.ErrUnexpectedEOF when the stream
// ends inside a frame.
func (s *EventStream) Next() (Event, error) {
	frame, err := ReadFrame(s.body)
	if err != nil {
		return Event{}, err //nolint:wrapcheck // io.EOF is the clean end of the stream, the caller checks it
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

// Close ends the stream on the master side. The node releases its subscription when it sees the end.
func (s *EventStream) Close() error {
	if err := s.body.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		return fmt.Errorf("close the event stream: %w", err)
	}
	return nil
}
