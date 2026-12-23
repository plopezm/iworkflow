package relayproto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// ErrBadStreamFrame reports a stream frame that is malformed or larger than MaxFramePayload.
var ErrBadStreamFrame error = errors.New("invalid stream frame")

// MaxFramePayload bounds the payload of one stream frame, so a peer cannot make the other side allocate without limit.
const MaxFramePayload int = 64 << 10

// FrameKind tells what a stream frame carries.
type FrameKind byte

const (
	// FrameOpen is the first frame a master sends on a terminal stream: a JSON TerminalOpen.
	FrameOpen FrameKind = 1

	// FrameInput carries the bytes the master types into the program.
	FrameInput FrameKind = 2

	// FrameOutput carries the bytes the program writes, in order.
	FrameOutput FrameKind = 3

	// FrameResize is a JSON TerminalResize: the window size of the program changed.
	FrameResize FrameKind = 4

	// FrameExit is the last frame of a terminal stream: a JSON TerminalExit.
	FrameExit FrameKind = 5

	// FrameEvent carries one JSON Event of the event stream.
	FrameEvent FrameKind = 6

	// FrameHeartbeat carries no payload. A node sends it on an event stream that has nothing else to send, so the master
	// can tell a quiet node from a dead one.
	FrameHeartbeat FrameKind = 7
)

// Frame is one unit of a stream: a kind and its payload.
type Frame struct {
	Kind    FrameKind
	Payload []byte
}

const frameHeaderBytes int = 5

// WriteFrame writes one frame: its kind, the payload length as 4 big-endian bytes, then the payload. A payload over
// MaxFramePayload is refused before anything is written.
func WriteFrame(w io.Writer, kind FrameKind, payload []byte) error {
	if len(payload) > MaxFramePayload {
		return fmt.Errorf("%w: a payload of %d bytes is over the %d limit", ErrBadStreamFrame, len(payload), MaxFramePayload)
	}
	buf := make([]byte, frameHeaderBytes+len(payload))
	buf[0] = byte(kind)
	binary.BigEndian.PutUint32(buf[1:frameHeaderBytes], uint32(len(payload))) //nolint:gosec // bounded by MaxFramePayload above
	copy(buf[frameHeaderBytes:], payload)
	if _, err := w.Write(buf); err != nil {
		return fmt.Errorf("write a stream frame: %w", err)
	}
	return nil
}

// ReadFrame reads one frame. A clean end of the stream before a frame is io.EOF; a frame cut short is
// io.ErrUnexpectedEOF; a length over MaxFramePayload is ErrBadStreamFrame, refused before the payload is allocated.
func ReadFrame(r io.Reader) (Frame, error) {
	header := make([]byte, frameHeaderBytes)
	if _, err := io.ReadFull(r, header); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return Frame{}, io.ErrUnexpectedEOF
		}
		return Frame{}, err //nolint:wrapcheck // io.EOF is the clean end of the stream, the caller checks it
	}
	length := binary.BigEndian.Uint32(header[1:])
	if length > uint32(MaxFramePayload) { //nolint:gosec // MaxFramePayload is a small positive constant
		return Frame{}, fmt.Errorf("%w: a payload of %d bytes is over the %d limit", ErrBadStreamFrame, length, MaxFramePayload)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		if errors.Is(err, io.EOF) {
			return Frame{}, io.ErrUnexpectedEOF
		}
		return Frame{}, fmt.Errorf("read a stream frame: %w", err)
	}
	return Frame{Kind: FrameKind(header[0]), Payload: payload}, nil
}
