package pty

import (
	"bytes"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// wholeStream is an eviction point past every sequence: all the modes count as evicted.
const wholeStream int = math.MaxInt

// fill appends enough 100-byte lines to make the scrollback wrap, evicting everything written before.
func fill(output *sharedOutput) {
	line := append(bytes.Repeat([]byte("x"), 99), '\n')
	for written := 0; written < scrollbackLimit+len(line); written += len(line) {
		output.append(line)
	}
}

func TestModeTrackerRestoresTheAlternateScreenFirstThenTheMouseModes(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("hello \x1b[?1000;1006h\x1b[?1049h drawing"))

	assert.Equal(t, "\x1b[?1049h\x1b[?1000h\x1b[?1006h", string(tracker.preamble(wholeStream)))
}

func TestModeTrackerForgetsAModeTheProgramReset(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1000l\x1b[?1049l"))

	assert.Empty(t, tracker.preamble(wholeStream))
}

func TestModeTrackerFollowsASequenceSplitAcrossReads(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("abc\x1b[?10"))
	tracker.feed([]byte("49h"))

	assert.Equal(t, "\x1b[?1049h", string(tracker.preamble(wholeStream)))
}

func TestModeTrackerRestoresADefaultOnModeTheProgramSwitchedOff(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[?25l\x1b[?7l"))

	assert.Equal(t, "\x1b[?7l\x1b[?25l", string(tracker.preamble(wholeStream)))
}

func TestModeTrackerIgnoresOtherEscapeSequences(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[31mred\x1b[0m \x1b[2J\x1b[H \x1b[?9999h text"))

	assert.Empty(t, tracker.preamble(wholeStream))
}

func TestModeTrackerSkipsAModeWhoseSequenceIsStillInsideTheReplay(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[?1049h"))
	tracker.feed([]byte("history\x1b[?1000h"))
	evictedUpToTheFirstSequence := len("\x1b[?1049h")

	assert.Equal(t, "\x1b[?1049h", string(tracker.preamble(evictedUpToTheFirstSequence)))
}

func TestSubscribeReplaysTheModesAfterTheirSequencesWereEvicted(t *testing.T) {
	output := newSharedOutput()
	output.append([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h"))
	fill(output)

	replay, _, detach := output.subscribe()
	defer detach()

	assert.True(t, bytes.HasPrefix(replay, []byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h")))
	assert.Equal(t, 1, bytes.Count(replay, []byte("\x1b[?1049h")), "the original sequence was evicted")
}

func TestSubscribeDoesNotPrependModesWhileTheirSequencesAreStillInTheReplay(t *testing.T) {
	output := newSharedOutput()
	output.append([]byte("shell history\r\n\x1b[?1049h\x1b[?1000h"))

	replay, _, detach := output.subscribe()
	defer detach()

	// The replay is the whole stream: the normal-screen history must come first, on the normal screen.
	assert.Equal(t, "shell history\r\n\x1b[?1049h\x1b[?1000h", string(replay))
}

func TestSubscribePrependsOnlyTheModesSetBeforeTheRetainedOutput(t *testing.T) {
	output := newSharedOutput()
	output.append([]byte("\x1b[?1049h\x1b[?1000h"))
	fill(output)
	// Set again inside the retained output: the replay carries it, so the preamble must not.
	output.append([]byte("\x1b[?1000h\x1b[?1006h"))

	replay, _, detach := output.subscribe()
	defer detach()

	assert.True(t, bytes.HasPrefix(replay, []byte("\x1b[?1049hx")), "only the alternate screen is prepended")
	assert.Equal(t, 1, bytes.Count(replay, []byte("\x1b[?1000h")))
	assert.Equal(t, 1, bytes.Count(replay, []byte("\x1b[?1006h")))
}
