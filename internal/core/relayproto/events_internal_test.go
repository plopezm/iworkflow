package relayproto

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedBody serves the bytes of frames, then fails with err, the way a stream fails when the network does. during,
// when set, runs once before the first read, so a test can fire the idle timer while a read is in flight.
type scriptedBody struct {
	frames *bytes.Reader
	err    error
	during func()
	closed bool
}

func (b *scriptedBody) Read(p []byte) (int, error) {
	if b.during != nil {
		during := b.during
		b.during = nil
		during()
	}
	if b.frames.Len() > 0 {
		return b.frames.Read(p)
	}
	return 0, b.err
}

func (b *scriptedBody) Close() error {
	b.closed = true
	return nil
}

// eventFrame is one encoded event frame with the given sequence number.
func eventFrame(t *testing.T, seq string) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, WriteFrame(&buf, FrameEvent, []byte(`{"seq":`+seq+`,"kind":"hook","task":"ws/t","payload":{}}`)))
	return buf.Bytes()
}

// A timer that fires after its read has returned must not outlive that read: the next read fails for its own reason,
// and that reason is reported, not an idle expiry left over from the earlier timer.
func TestEventStreamLateTimerDoesNotMisclassifyALaterError(t *testing.T) {
	reset := errors.New("connection reset by peer")
	body := &scriptedBody{frames: bytes.NewReader(eventFrame(t, "1")), err: reset}
	var fire func()
	stream := &EventStream{body: body, idle: time.Second, arm: func(_ time.Duration, expire func()) func() {
		fire = expire
		return func() {}
	}}

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, uint64(1), first.Seq)

	fire() // the timer of the first read fires after the read returned
	_, err = stream.Next()

	assert.ErrorIs(t, err, reset)
	assert.NotErrorIs(t, err, ErrEventStreamIdle)
	assert.False(t, body.closed, "a timer that fires after its read must not close the body")
}

// A timer that fires while a read is in flight can still see the frame arrive. The frame is delivered, and the stream
// is over after it: the next call reports the idle expiry instead of reading a closed body.
func TestEventStreamTimerFiringDuringAReadDeliversTheFrameThenIdles(t *testing.T) {
	body := &scriptedBody{frames: bytes.NewReader(eventFrame(t, "1")), err: errors.New("the body is closed")}
	var fire func()
	stream := &EventStream{body: body, idle: time.Second, arm: func(_ time.Duration, expire func()) func() {
		fire = expire
		return func() {}
	}}
	body.during = func() { fire() }

	first, err := stream.Next()
	require.NoError(t, err, "the frame that arrived in time is delivered")
	assert.Equal(t, uint64(1), first.Seq)
	assert.True(t, body.closed)

	_, err = stream.Next()
	assert.ErrorIs(t, err, ErrEventStreamIdle)
}
