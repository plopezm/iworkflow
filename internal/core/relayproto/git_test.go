package relayproto_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBundleFrameRoundTripLeavesTheBundleInTheStream(t *testing.T) {
	header := relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"}
	frame, err := relayproto.EncodeBundleFrame(header)
	require.NoError(t, err)
	stream := bytes.NewReader(append(frame, []byte("BUNDLE-BYTES")...))

	got, err := relayproto.ReadBundleFrame(stream)

	require.NoError(t, err)
	assert.Equal(t, header, got)
	rest, err := io.ReadAll(stream)
	require.NoError(t, err)
	assert.Equal(t, "BUNDLE-BYTES", string(rest), "the reader stops at the end of the frame so the bundle streams from there")
}

func TestReadBundleFrameRejectsMalformedHeaders(t *testing.T) {
	tests := []struct {
		name  string
		frame []byte
		want  error
	}{
		{name: "zero length", frame: []byte{0, 0, 0, 0}, want: relayproto.ErrBadFrame},
		{name: "length above the limit", frame: []byte{0xff, 0xff, 0xff, 0xff}, want: relayproto.ErrBadFrame},
		{name: "header that is not JSON", frame: append([]byte{0, 0, 0, 3}, []byte("{x}")...), want: relayproto.ErrBadFrame},
		{name: "header cut short", frame: []byte{0, 0, 0, 9, '{'}},
		{name: "no length at all", frame: []byte{0x01}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := relayproto.ReadBundleFrame(bytes.NewReader(tt.frame))

			require.Error(t, err)
			if tt.want != nil {
				assert.ErrorIs(t, err, tt.want)
			}
		})
	}
}

// TestBundleFrameWithoutADeclaredSizeIsTheFrameOlderMastersSend pins the wire compatibility of the additive size: a
// header that declares no size is byte for byte the frame a master sent before the field existed.
func TestBundleFrameWithoutADeclaredSizeIsTheFrameOlderMastersSend(t *testing.T) {
	frame, err := relayproto.EncodeBundleFrame(relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})
	require.NoError(t, err)

	assert.Equal(t, append([]byte{0, 0, 0, 39}, []byte(`{"repo":"proj","ref":"refs/heads/main"}`)...), frame)
}

// TestBundleFrameRefusesANegativeDeclaredSize pins that a negative size is refused on both sides of the wire.
func TestBundleFrameRefusesANegativeDeclaredSize(t *testing.T) {
	_, err := relayproto.EncodeBundleFrame(relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main", Size: -1})
	assert.ErrorIs(t, err, relayproto.ErrBadFrame)

	frame := append([]byte{0, 0, 0, 0}, []byte(`{"repo":"proj","ref":"refs/heads/main","size":-1}`)...)
	frame[3] = byte(len(frame) - 4)
	_, err = relayproto.ReadBundleFrame(bytes.NewReader(frame))
	assert.ErrorIs(t, err, relayproto.ErrBadFrame)
}

func TestEncodeBundleFrameRefusesAHeaderAboveTheLimit(t *testing.T) {
	_, err := relayproto.EncodeBundleFrame(relayproto.BundleHeader{Repo: strings.Repeat("a", int(relayproto.MaxBundleFrameBytes)), Ref: "refs/heads/main"})

	assert.ErrorIs(t, err, relayproto.ErrBadFrame)
}
