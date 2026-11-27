package pty

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestModeTrackerRestoresTheAlternateScreenAndMouseModesTheProgramSet(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("hello \x1b[?1049h\x1b[?1000;1006h drawing"))

	preamble := string(tracker.preamble())

	assert.Contains(t, preamble, "\x1b[?1049h")
	assert.Contains(t, preamble, "\x1b[?1000h")
	assert.Contains(t, preamble, "\x1b[?1006h")
	// The alternate screen comes first, so the other modes are set on it.
	assert.Less(t, bytes.Index([]byte(preamble), []byte("1049")), bytes.Index([]byte(preamble), []byte("1000")))
}

func TestModeTrackerForgetsAModeTheProgramReset(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1000l\x1b[?1049l"))

	assert.Empty(t, tracker.preamble())
}

func TestModeTrackerFollowsASequenceSplitAcrossReads(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("abc\x1b[?10"))
	tracker.feed([]byte("49h"))

	assert.Equal(t, "\x1b[?1049h", string(tracker.preamble()))
}

func TestModeTrackerRestoresADefaultOnModeTheProgramSwitchedOff(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[?25l\x1b[?7l"))

	preamble := string(tracker.preamble())

	assert.Contains(t, preamble, "\x1b[?25l")
	assert.Contains(t, preamble, "\x1b[?7l")
}

func TestModeTrackerIgnoresOtherEscapeSequences(t *testing.T) {
	var tracker modeTracker
	tracker.feed([]byte("\x1b[31mred\x1b[0m \x1b[2J\x1b[H \x1b[?9999h text"))

	assert.Empty(t, tracker.preamble())
}

func TestSubscribeReplaysTheModesEvenAfterTheirSequencesLeftTheScrollback(t *testing.T) {
	output := newSharedOutput()
	output.append([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h"))
	line := bytes.Repeat([]byte("x"), 99)
	line = append(line, '\n')
	for written := 0; written < scrollbackLimit+len(line); written += len(line) {
		output.append(line)
	}

	replay, _, detach := output.subscribe()
	defer detach()

	assert.False(t, bytes.Contains(replay[len(modePreambleOf(replay)):], []byte("\x1b[?1049h")), "the original sequence was evicted")
	assert.True(t, bytes.HasPrefix(replay, []byte("\x1b[?1049h")))
	assert.Contains(t, string(replay[:64]), "\x1b[?1000h")
	assert.Contains(t, string(replay[:64]), "\x1b[?1006h")
}

// modePreambleOf returns the leading private-mode sequences of a replay.
func modePreambleOf(replay []byte) []byte {
	end := 0
	for end < len(replay) && replay[end] == 0x1b {
		close := bytes.IndexAny(replay[end:], "hl")
		if close < 0 {
			break
		}
		end += close + 1
	}
	return replay[:end]
}
