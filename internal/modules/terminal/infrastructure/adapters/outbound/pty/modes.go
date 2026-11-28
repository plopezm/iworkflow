package pty

import "strconv"

// trackedMode is a DEC private mode the replay must restore: a program sets it once when it starts,
// long before the scrollback limit evicts that sequence, and the browser terminal is reset on every
// reconnection. Without it a reattached full-screen program (pi, vim...) would run on the normal
// screen, with no mouse reporting, so the wheel would scroll the terminal instead of the program.
type trackedMode struct {
	code int
	// onByDefault says the terminal starts with the mode set, so only switching it off is replayed.
	onByDefault bool
}

// trackedModes lists the modes in replay order: the alternate screen first, so the rest are set on it.
var trackedModes = []trackedMode{
	{code: 1049},
	{code: 1047},
	{code: 47},
	{code: 1},
	{code: 7, onByDefault: true},
	{code: 25, onByDefault: true},
	{code: 1000},
	{code: 1002},
	{code: 1003},
	{code: 1004},
	{code: 1005},
	{code: 1006},
	{code: 1015},
	{code: 2004},
}

// parser states of modeTracker.
const (
	stateText int = iota
	stateEsc
	stateCSI
	stateParams
)

// maxModeParams bounds the parameter bytes of one sequence, so a stream that never ends it cannot grow the buffer.
const maxModeParams int = 64

// modeTracker follows the DEC private mode sequences (ESC [ ? Pm h|l) of the output of a session. It
// keeps its parser state between feeds because a sequence can be split across two reads of the PTY.
// The caller serializes access.
type modeTracker struct {
	state  int
	params []byte
	// pos is the number of bytes fed so far: the absolute offset of the end of the stream.
	pos int
	set map[int]bool
	// at is the absolute offset of the end of the sequence that last set or reset each mode.
	at map[int]int
}

// feed reads a chunk of output and updates the modes.
func (t *modeTracker) feed(chunk []byte) {
	for _, b := range chunk {
		t.pos++
		switch t.state {
		case stateText:
			if b == 0x1b {
				t.state = stateEsc
			}
		case stateEsc:
			t.state = stateText
			switch b {
			case '[':
				t.state = stateCSI
			case 0x1b:
				t.state = stateEsc
			}
		case stateCSI:
			if b == '?' {
				t.state = stateParams
				t.params = t.params[:0]
				continue
			}
			t.state = stateText
			if b == 0x1b {
				t.state = stateEsc
			}
		case stateParams:
			t.feedParam(b)
		}
	}
}

func (t *modeTracker) feedParam(b byte) {
	switch {
	case b >= '0' && b <= '9' || b == ';':
		if len(t.params) >= maxModeParams {
			t.state = stateText
			return
		}
		t.params = append(t.params, b)
	case b == 'h' || b == 'l':
		t.apply(b == 'h')
		t.state = stateText
	case b == 0x1b:
		t.state = stateEsc
	default:
		t.state = stateText
	}
}

// apply sets or resets every mode listed in the collected parameters.
func (t *modeTracker) apply(enabled bool) {
	start := 0
	for i := 0; i <= len(t.params); i++ {
		if i < len(t.params) && t.params[i] != ';' {
			continue
		}
		if code, err := strconv.Atoi(string(t.params[start:i])); err == nil {
			t.record(code, enabled)
		}
		start = i + 1
	}
}

func (t *modeTracker) record(code int, enabled bool) {
	for _, mode := range trackedModes {
		if mode.code != code {
			continue
		}
		if t.set == nil {
			t.set = make(map[int]bool)
			t.at = make(map[int]int)
		}
		t.set[code] = enabled
		t.at[code] = t.pos
		return
	}
}

// preamble returns the sequences that bring a freshly reset terminal to the tracked state for the modes
// whose last sequence ended at or before evicted, the number of bytes the replay no longer holds. A mode
// whose last sequence is still inside the replay is left out: the replay carries it, in order, and
// adding it up front would move the output printed before it onto the wrong screen. Only the modes the
// program set, and the default-on modes it switched off, are returned.
func (t *modeTracker) preamble(evicted int) []byte {
	var out []byte
	for _, mode := range trackedModes {
		enabled, seen := t.set[mode.code]
		if !seen || enabled == mode.onByDefault || t.at[mode.code] > evicted {
			continue
		}
		suffix := byte('l')
		if enabled {
			suffix = 'h'
		}
		out = append(out, 0x1b, '[', '?')
		out = strconv.AppendInt(out, int64(mode.code), 10)
		out = append(out, suffix)
	}
	return out
}
