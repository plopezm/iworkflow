package relayproto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frames keep their kind and their bytes exactly, and a read at the end of the stream is io.EOF.
func TestFrameRoundTripKeepsKindAndPayload(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, WriteFrame(&buf, FrameOutput, []byte("hola\x00\xff bytes")))
	require.NoError(t, WriteFrame(&buf, FrameExit, nil))

	first, err := ReadFrame(&buf)
	require.NoError(t, err)
	assert.Equal(t, FrameOutput, first.Kind)
	assert.Equal(t, []byte("hola\x00\xff bytes"), first.Payload)

	second, err := ReadFrame(&buf)
	require.NoError(t, err)
	assert.Equal(t, FrameExit, second.Kind)
	assert.Empty(t, second.Payload)

	_, err = ReadFrame(&buf)
	assert.ErrorIs(t, err, io.EOF)
}

// A payload over the limit is refused when written, and a header that announces one is refused when read, before any
// of the payload is allocated.
func TestFrameRefusesAnOversizedPayloadOnBothEnds(t *testing.T) {
	var buf bytes.Buffer
	err := WriteFrame(&buf, FrameInput, make([]byte, MaxFramePayload+1))
	assert.ErrorIs(t, err, ErrBadStreamFrame)
	assert.Zero(t, buf.Len(), "nothing is written for a refused frame")

	header := make([]byte, 5)
	header[0] = byte(FrameInput)
	binary.BigEndian.PutUint32(header[1:], uint32(MaxFramePayload+1))
	_, err = ReadFrame(bytes.NewReader(header))
	assert.ErrorIs(t, err, ErrBadStreamFrame)
}

// A frame cut short is an unexpected end, not a clean end of the stream.
func TestFrameCutShortIsAnUnexpectedEnd(t *testing.T) {
	header := make([]byte, 5)
	header[0] = byte(FrameOutput)
	binary.BigEndian.PutUint32(header[1:], 5)
	_, err := ReadFrame(bytes.NewReader(append(header, 'a', 'b')))
	assert.True(t, errors.Is(err, io.ErrUnexpectedEOF), "got %v", err)

	_, err = ReadFrame(bytes.NewReader(header[:3]))
	assert.True(t, errors.Is(err, io.ErrUnexpectedEOF), "a cut header is an unexpected end too: %v", err)
}
