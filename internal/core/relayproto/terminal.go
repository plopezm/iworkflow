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
	"sync"
)

// TerminalPath opens a terminal stream on a node: one HTTP/2 request whose body carries the master's frames and whose
// answer carries the node's frames, so both directions flow at once over one stream.
const TerminalPath string = BasePath + "/terminal"

// Bounds of the window size a terminal may be opened or resized to.
const (
	MinTerminalSize int = 1
	MaxTerminalSize int = 1000
)

// TerminalHookClaude names the Claude Code hooks of a launch: the node writes the settings that report the agent's
// lifecycle under its own cache and passes them to the program, so the events reach the master on the event stream (S11).
const TerminalHookClaude string = "claude"

// TerminalHookPi names the side channel of pi and gentle-shell: the node writes the extension that reports the run under its
// cache, passes it to the program with -e, and sets the events file and the gentle-shell host flag in the environment of the
// program. The events are the lines the extension appends, so the master reads them as it reads a local run.
const TerminalHookPi string = "pi"

// TerminalHookCodex names the codex status hooks of a launch: the node writes the hook block into the codex config of its own
// codex home, approved by the user in codex's review, and sets the events file of the launch in the environment. The events
// are the lines the hooks append, so the master reads them as it reads a local run.
const TerminalHookCodex string = "codex"

// CodeProgramNotFound refuses a launch whose program the node does not have. The node resolves the program by its name,
// so the message names the program to install or configure on that node (S14).
const CodeProgramNotFound ErrorCode = "program_not_found"

// TerminalOpen is the first frame of a terminal stream. Path is the workspace-relative folder the program starts in,
// Name and Args are the program. An empty Name runs the node's own login shell, which is how a task terminal opens: the
// master cannot name a shell that exists on its own PC. The program's environment is the node's own: no secret is sent by
// the master (S14). Hook names the side channel the node installs for the program (TerminalHookClaude or TerminalHookPi),
// or is empty for none; a hook needs a Name. The node adds the arguments and the environment of its own hook, and no path
// of the master is sent.
type TerminalOpen struct {
	Path string   `json:"path"`
	Name string   `json:"name"`
	Args []string `json:"args"`
	Rows int      `json:"rows"`
	Cols int      `json:"cols"`
	Hook string   `json:"hook,omitempty"`
}

// TerminalResize is the window size the master sets on a running program.
type TerminalResize struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

// TerminalExit is the last frame of a terminal stream: the exit code of the program, -1 when it was killed.
type TerminalExit struct {
	Code int `json:"code"`
}

// Terminal is the master side of a terminal stream: the program's output is read from it, and its input, window size
// and close go to the node. Read and Write may run from different goroutines; Write and Resize are serialized.
type Terminal struct {
	writeMu  sync.Mutex
	pipe     *io.PipeWriter
	body     io.ReadCloser
	pending  []byte
	ended    bool
	exited   bool
	exitCode int
	closed   sync.Once
	closeErr error
}

// OpenTerminal starts the program of open on the node and returns the stream. The node refuses a folder outside its
// roots and a window size out of range before it starts anything, and the refusal is a *RemoteError.
func OpenTerminal(ctx context.Context, client *http.Client, baseURL string, open TerminalOpen) (*Terminal, error) {
	payload, err := json.Marshal(open)
	if err != nil {
		return nil, fmt.Errorf("encode the terminal request: %w", err)
	}
	reader, writer := io.Pipe()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+TerminalPath, reader)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("build the terminal request: %w", err)
	}
	req.Header.Set(versionHeader, strconv.Itoa(ProtocolVersion))
	req.Header.Set("Content-Type", "application/octet-stream")
	// The transport reads the request body only once the request is sent, so the open frame is written beside it. A
	// failed write closes the pipe with its cause, which ends the request body too.
	go func() {
		if err := WriteFrame(writer, FrameOpen, payload); err != nil {
			_ = writer.CloseWithError(err)
		}
	}()
	resp, err := client.Do(req)
	if err != nil {
		_ = reader.CloseWithError(err)
		_ = writer.CloseWithError(err)
		return nil, fmt.Errorf("open the terminal: %w", err)
	}
	if resp.ProtoMajor != 2 {
		_ = resp.Body.Close()
		_ = reader.CloseWithError(ErrNotHTTP2)
		_ = writer.CloseWithError(ErrNotHTTP2)
		return nil, ErrNotHTTP2
	}
	if resp.StatusCode != http.StatusOK {
		err := answerError(resp)
		_ = resp.Body.Close()
		_ = reader.CloseWithError(err)
		_ = writer.CloseWithError(err)
		return nil, err
	}
	return &Terminal{pipe: writer, body: resp.Body}, nil
}

// Read returns the output of the program. It returns io.EOF once the program has exited, and ExitCode then reports how.
// A stream that ends without the exit frame is io.ErrUnexpectedEOF: the node or the link went away.
func (t *Terminal) Read(p []byte) (int, error) {
	for len(t.pending) == 0 {
		if t.ended {
			return 0, io.EOF
		}
		frame, err := ReadFrame(t.body)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, fmt.Errorf("read the terminal: %w", err)
		}
		switch frame.Kind {
		case FrameOutput:
			t.pending = frame.Payload
		case FrameExit:
			var exit TerminalExit
			if err := json.Unmarshal(frame.Payload, &exit); err != nil {
				return 0, fmt.Errorf("decode the exit of the program: %w", err)
			}
			t.exitCode, t.exited, t.ended = exit.Code, true, true
		default:
			return 0, fmt.Errorf("%w: frame kind %d on a terminal stream", ErrBadStreamFrame, frame.Kind)
		}
	}
	n := copy(p, t.pending)
	t.pending = t.pending[n:]
	return n, nil
}

// Write sends input to the program. A payload larger than one frame is sent in several frames.
func (t *Terminal) Write(p []byte) (int, error) {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	written := 0
	for written < len(p) {
		end := min(written+MaxFramePayload, len(p))
		if err := WriteFrame(t.pipe, FrameInput, p[written:end]); err != nil {
			return written, err
		}
		written = end
	}
	return written, nil
}

// Resize sets the window size of the program on the node.
func (t *Terminal) Resize(rows int, cols int) error {
	if rows < MinTerminalSize || rows > MaxTerminalSize || cols < MinTerminalSize || cols > MaxTerminalSize {
		return fmt.Errorf("a window of %dx%d is out of range", cols, rows)
	}
	payload, err := json.Marshal(TerminalResize{Rows: rows, Cols: cols})
	if err != nil {
		return fmt.Errorf("encode the resize: %w", err)
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return WriteFrame(t.pipe, FrameResize, payload)
}

// ExitCode returns the exit code of the program once Read has reported the end of the output. It reports false before
// that.
func (t *Terminal) ExitCode() (int, bool) {
	return t.exitCode, t.exited
}

// Close ends the stream: the node stops the program when it still runs. It is safe to call more than once.
func (t *Terminal) Close() error {
	t.closed.Do(func() {
		t.closeErr = errors.Join(t.pipe.Close(), t.body.Close())
	})
	return t.closeErr
}
