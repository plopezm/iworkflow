package irelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay/pty"
)

// terminalNode starts a node with one workspace folder for the terminal tests, and returns the folder's name.
func terminalNode(t *testing.T) (gitNode, string) {
	t.Helper()
	node := startGitNode(t)
	require.NoError(t, os.MkdirAll(node.worktree("ws/term"), 0o750))
	return node, "ws/term"
}

// terminalNodeLogged is terminalNode on a node that logs to logs.
func terminalNodeLogged(t *testing.T, logs *lockedBuffer) (gitNode, string) {
	t.Helper()
	node := startGitNodeLogged(t, DefaultLimits(), slog.New(slog.NewTextHandler(logs, nil)))
	require.NoError(t, os.MkdirAll(node.worktree("ws/term"), 0o750))
	return node, "ws/term"
}

// pidProgram records its own pid in program.pid of the folder, reports that it is ready and then runs for a minute. A
// test that closes the stream can then check that the process is gone.
const pidProgram string = `echo $$ > program.pid; printf ready; exec sleep 60`

// readPID returns the pid pidProgram recorded in folder.
func readPID(t *testing.T, node gitNode, folder string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(node.worktree(folder), "program.pid"))
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	require.NoError(t, err)
	return pid
}

// processRunning reports whether a process with pid still exists. Signal 0 only works on Unix, so the tests that use
// it skip on Windows.
func processRunning(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// readUntilContains reads the terminal until the output has want in it, or fails when the stream ends first.
func readUntilContains(t *testing.T, term *relayproto.Terminal, want string) string {
	t.Helper()
	var got strings.Builder
	buf := make([]byte, 1024)
	for !strings.Contains(got.String(), want) {
		n, err := term.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			require.Failf(t, "the stream ended before the expected output", "want %q, got %q: %v", want, got.String(), err)
		}
	}
	return got.String()
}

// readAll reads the terminal to its end and returns everything the program wrote.
func readAll(t *testing.T, term *relayproto.Terminal) string {
	t.Helper()
	var got strings.Builder
	buf := make([]byte, 1024)
	for {
		n, err := term.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			require.ErrorIs(t, err, io.EOF)
			return got.String()
		}
	}
}

// frameBytes encodes one stream frame, for the tests that send frames by hand.
func frameBytes(t *testing.T, kind relayproto.FrameKind, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, relayproto.WriteFrame(&buf, kind, payload))
	return buf.Bytes()
}

// openFrame encodes the first frame of a terminal stream for open.
func openFrame(t *testing.T, open relayproto.TerminalOpen) []byte {
	t.Helper()
	payload, err := json.Marshal(open)
	require.NoError(t, err)
	return frameBytes(t, relayproto.FrameOpen, payload)
}

// openRawTerminal opens a terminal stream whose first frame is open, bytes the test chooses, so a test can send what the
// master's own client would not. It returns the status of the answer, its body, and the writer of the master's side. The
// body is closed when the test ends.
func openRawTerminal(t *testing.T, node gitNode, open []byte) (int, io.ReadCloser, *io.PipeWriter) {
	t.Helper()
	reader, writer := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, node.url+relayproto.TerminalPath, reader)
	require.NoError(t, err)
	req.Header.Set("Relay-Protocol-Version", currentVersion())
	req.Header.Set("Content-Type", "application/octet-stream")
	go func() { _, _ = writer.Write(open) }() //nolint:errcheck // a refused stream closes the pipe under it
	resp, err := node.client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = writer.Close()
		_ = resp.Body.Close()
	})
	return resp.StatusCode, resp.Body, writer
}

// readUntilExit reads the node's frames until the exit frame and returns it. A stream that ends first fails the test.
func readUntilExit(t *testing.T, body io.Reader) relayproto.TerminalExit {
	t.Helper()
	for {
		frame, err := relayproto.ReadFrame(body)
		require.NoError(t, err, "the stream ended before the exit frame")
		if frame.Kind == relayproto.FrameExit {
			var exit relayproto.TerminalExit
			require.NoError(t, json.Unmarshal(frame.Payload, &exit))
			return exit
		}
	}
}

// readFrames reads the node's frames until the stream ends. It returns the output, whether an exit frame came, and how
// the stream ended.
func readFrames(body io.Reader) (string, bool, error) {
	var output strings.Builder
	exited := false
	for {
		frame, err := relayproto.ReadFrame(body)
		if err != nil {
			return output.String(), exited, err
		}
		switch frame.Kind {
		case relayproto.FrameOutput:
			output.Write(frame.Payload)
		case relayproto.FrameExit:
			exited = true
		}
	}
}

// The program runs in the folder of the request, its output and its input flow both ways, and its exit code is reported
// when it ends.
func TestTerminalRunsTheProgramInTheFolderAndStreamsBothWays(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder,
		Name: "sh",
		Args: []string{"-c", `pwd; printf ready; read line; printf 'got:%s' "$line"; exit 3`},
		Rows: 24,
		Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	first := readUntilContains(t, term, "ready")
	assert.Contains(t, first, filepath.Base(node.worktree(folder)), "the program starts in the requested folder")
	_, err = term.Write([]byte("hi\n"))
	require.NoError(t, err)
	rest := readAll(t, term)
	assert.Contains(t, first+rest, "got:hi", "the input reaches the program and its output comes back")

	code, exited := term.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 3, code)
}

// A resize sent by the master is the window size the program sees.
func TestTerminalResizeReachesTheProgram(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `printf ready; read line; stty size`}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	readUntilContains(t, term, "ready")
	require.NoError(t, term.Resize(30, 100))
	_, err = term.Write([]byte("go\n"))
	require.NoError(t, err)
	assert.Contains(t, readAll(t, term), "30 100")
}

// A folder outside the roots, and a window size that is not usable, are refused before a program starts.
func TestTerminalRefusesWhatItMustNotRun(t *testing.T) {
	node, _ := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: "../escape", Name: "sh", Args: []string{"-c", "true"}, Rows: 24, Cols: 80,
	})
	var outside *relayproto.RemoteError
	require.True(t, errors.As(err, &outside), "got %v", err)
	assert.Equal(t, relayproto.CodeInvalidPath, outside.Code)

	_, err = relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: "ws/term", Name: "sh", Args: []string{"-c", "true"}, Rows: 0, Cols: 80,
	})
	var size *relayproto.RemoteError
	require.True(t, errors.As(err, &size), "got %v", err)
	assert.Equal(t, relayproto.CodeInvalidRequest, size.Code)
}

// The root, an empty folder, the cache folder and a folder that does not exist are not starting points for a program.
func TestTerminalRefusesFoldersItDoesNotStartAProgramIn(t *testing.T) {
	node, _ := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tests := []struct {
		name   string
		path   string
		status int
	}{
		{name: "the root", path: ".", status: http.StatusBadRequest},
		{name: "an empty folder", path: "", status: http.StatusBadRequest},
		{name: "the cache folder", path: "relay-cache", status: http.StatusBadRequest},
		{name: "a folder inside the cache", path: "relay-cache/proj.git", status: http.StatusBadRequest},
		{name: "a folder that does not exist", path: "ws/missing", status: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
				Path: tt.path, Name: "sh", Args: []string{"-c", "true"}, Rows: 24, Cols: 80,
			})
			requireRefusal(t, err, tt.status, relayproto.CodeInvalidPath)
		})
	}
}

// A request that names no program but still carries arguments is refused: the arguments belong to a program that is not
// named, and dropping them would open a login shell in their place. Without a program and without arguments the request
// asks for the login shell, as before.
func TestTerminalRefusesArgumentsWithoutAProgram(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Args: []string{"-c", "printf ran-without-a-program"}, Rows: 24, Cols: 80,
	})
	requireRefusal(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
}

// A stream whose first frame is not the terminal request, or whose request is not JSON, is refused before anything runs.
func TestTerminalRefusesAMalformedOpeningRequest(t *testing.T) {
	node, _ := terminalNode(t)
	tests := []struct {
		name  string
		frame []byte
	}{
		{name: "a first frame that is not open", frame: frameBytes(t, relayproto.FrameInput, []byte("x"))},
		{name: "a request that is not JSON", frame: frameBytes(t, relayproto.FrameOpen, []byte("{not json"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body, _ := openRawTerminal(t, node, tt.frame)

			assert.Equal(t, http.StatusBadRequest, status)
			var answer relayproto.ErrorResponse
			require.NoError(t, json.NewDecoder(body).Decode(&answer))
			assert.Equal(t, relayproto.CodeInvalidRequest, answer.Code)
		})
	}
}

// A program that is on the node but cannot start is a failure of the node: it is answered generically, not as a refusal.
func TestTerminalReportsAProgramThatCannotStart(t *testing.T) {
	node, folder := terminalNode(t)
	script := filepath.Join(node.worktree(folder), "broken")
	require.NoError(t, os.WriteFile(script, []byte("#!/nonexistent/interpreter\n"), 0o700))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: script, Rows: 24, Cols: 80,
	})

	requireRefusal(t, err, http.StatusInternalServerError, relayproto.CodeInternal)
}

// Closing the master side stops the program on the node: the process is gone, not only Close returned.
func TestTerminalCloseStopsTheProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the process check needs signal 0, which Windows does not have")
	}
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", pidProgram}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	readUntilContains(t, term, "ready")
	pid := readPID(t, node, folder)
	require.True(t, processRunning(pid), "the program runs before the close")

	started := time.Now()
	require.NoError(t, term.Close())
	assert.Less(t, time.Since(started), 10*time.Second, "closing does not wait for the program to finish")
	assert.Eventually(t, func() bool { return !processRunning(pid) }, 5*time.Second, 50*time.Millisecond,
		"the program is stopped after the close")
}

// An input larger than one frame is sent in several frames, and the program reads all of it.
func TestTerminalSendsAnInputLargerThanOneFrameWhole(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `stty raw -echo; printf ready; head -c 150000 | wc -c`}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	readUntilContains(t, term, "ready")
	payload := bytes.Repeat([]byte("a"), 150000)
	written, err := term.Write(payload)
	require.NoError(t, err)
	assert.Equal(t, len(payload), written)
	assert.Contains(t, readAll(t, term), "150000", "the program read every byte of the input")
}

// A window size out of range is refused by the master itself, before any frame is sent.
func TestTerminalResizeRefusesAWindowOutOfRange(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `printf ready; read line`}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way
	readUntilContains(t, term, "ready")

	assert.Error(t, term.Resize(0, 80))
	assert.Error(t, term.Resize(24, relayproto.MaxTerminalSize+1))
	_, err = term.Write([]byte("go\n"))
	require.NoError(t, err)
	readAll(t, term)
	code, exited := term.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 0, code, "the refused resizes did not disturb the program")
}

// A frame the node does not accept ends the session with an error the master sees, and the program is stopped. The
// master gets no exit code: the stream simply ends, after the node has written why.
func TestTerminalEndsWithAnErrorWhenTheMasterSendsARefusedFrame(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the process check needs signal 0, which Windows does not have")
	}
	tests := []struct {
		name  string
		frame []byte
	}{
		{name: "a resize that is not JSON", frame: frameBytes(t, relayproto.FrameResize, []byte("{not json"))},
		{name: "a resize out of range", frame: frameBytes(t, relayproto.FrameResize, []byte(`{"rows":0,"cols":80}`))},
		{name: "a frame kind a master does not send", frame: frameBytes(t, relayproto.FrameKind(99), []byte("x"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, folder := terminalNode(t)
			status, body, writer := openRawTerminal(t, node, openFrame(t, relayproto.TerminalOpen{
				Path: folder, Name: "sh", Args: []string{"-c", pidProgram}, Rows: 24, Cols: 80,
			}))
			require.Equal(t, http.StatusOK, status)
			pid := waitForReady(t, node, folder)

			_, _ = writer.Write(tt.frame) //nolint:errcheck // the node may end the stream first
			output, exited, end := readFrames(body)

			assert.False(t, exited, "a refused session sends no exit code")
			assert.ErrorIs(t, end, io.EOF, "the stream ends early, which the master reads as an error")
			assert.Contains(t, output, "refused the input", "the master's terminal shows why the session ended")
			assert.Eventually(t, func() bool { return !processRunning(pid) }, 5*time.Second, 50*time.Millisecond,
				"the program is stopped")
		})
	}
}

// waitForReady reads the pid of pidProgram once the program has written its ready mark, which it does after the pid.
func waitForReady(t *testing.T, node gitNode, folder string) int {
	t.Helper()
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(filepath.Join(node.worktree(folder), "program.pid"))
		return err == nil && strings.HasSuffix(string(data), "\n")
	}, 5*time.Second, 20*time.Millisecond, "the program starts")
	return readPID(t, node, folder)
}

// After a normal exit the handler does not wait for the master's input: the master keeps its request body open, and the
// stream still ends at once, with no warning in the node log.
func TestTerminalEndsPromptlyAfterExitEvenWhileTheMasterKeepsItsInput(t *testing.T) {
	logs := &lockedBuffer{}
	node, folder := terminalNodeLogged(t, logs)
	status, body, writer := openRawTerminal(t, node, openFrame(t, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `printf ready; exit 3`}, Rows: 24, Cols: 80,
	}))
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, 3, readUntilExit(t, body).Code)
	_ = writer // the master neither writes nor closes its input

	started := time.Now()
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, body) //nolint:errcheck // the end of the stream is the signal
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(time.Second):
		require.FailNow(t, "the stream did not end after the exit frame while the master kept its input open")
	}
	assert.Less(t, time.Since(started), time.Second)
	assert.NotContains(t, logs.String(), "level=WARN", "a normal exit logs no warning")
}

// pumpInput returns an error for each frame it refuses, so the handler can end the session with it.
func TestPumpInputReturnsAnErrorForEachFrameItRefuses(t *testing.T) {
	running := make(chan struct{})
	oversized := []byte{byte(relayproto.FrameInput), 0x00, 0x01, 0x00, 0x01}
	tests := []struct {
		name    string
		input   []byte
		session *fakeSession
	}{
		{name: "a resize that is not JSON", input: frameBytes(t, relayproto.FrameResize, []byte("{not json")), session: &fakeSession{}},
		{name: "a resize out of range", input: frameBytes(t, relayproto.FrameResize, []byte(`{"rows":0,"cols":80}`)), session: &fakeSession{}},
		{name: "a resize the program refuses", input: frameBytes(t, relayproto.FrameResize, []byte(`{"rows":30,"cols":100}`)), session: &fakeSession{resizeErr: errors.New("ioctl failed")}},
		{name: "input the program refuses while it runs", input: frameBytes(t, relayproto.FrameInput, []byte("x")), session: &fakeSession{writeErr: errors.New("write failed")}},
		{name: "an unknown frame kind", input: frameBytes(t, relayproto.FrameKind(99), []byte("x")), session: &fakeSession{}},
		{name: "a frame over the payload limit", input: oversized, session: &fakeSession{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &TerminalHandler{}
			err := h.pumpInput(bytes.NewReader(tt.input), tt.session, running)
			assert.Error(t, err)
		})
	}
}

// pumpInput ends without an error when the stream ends, and when the program has already exited and so refuses what is
// sent: that is the normal end of a session, not a refusal.
func TestPumpInputEndsQuietly(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	running := make(chan struct{})
	resize := frameBytes(t, relayproto.FrameResize, []byte(`{"rows":30,"cols":100}`))
	tests := []struct {
		name        string
		input       []byte
		session     *fakeSession
		programDone <-chan struct{}
	}{
		{name: "the master closed the stream", input: nil, session: &fakeSession{}, programDone: running},
		{name: "a resize refused after the program exited", input: resize, session: &fakeSession{resizeErr: errors.New("closed")}, programDone: exited},
		{name: "input refused after the program exited", input: frameBytes(t, relayproto.FrameInput, []byte("x")), session: &fakeSession{writeErr: errors.New("closed")}, programDone: exited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &TerminalHandler{}
			assert.NoError(t, h.pumpInput(bytes.NewReader(tt.input), tt.session, tt.programDone))
		})
	}
}

// A valid resize is applied to the session and does not end the input.
func TestPumpInputAppliesAValidResize(t *testing.T) {
	session := &fakeSession{}
	input := frameBytes(t, relayproto.FrameResize, []byte(`{"rows":30,"cols":100}`))
	h := &TerminalHandler{}

	require.NoError(t, h.pumpInput(bytes.NewReader(input), session, make(chan struct{})))
	assert.Equal(t, [][2]int{{30, 100}}, session.resizes)
}

// fakeSession is a pty.Session that records what it is asked and fails the calls the test chooses.
type fakeSession struct {
	startErr  error
	resizeErr error
	writeErr  error
	resizes   [][2]int
}

var _ pty.Session = (*fakeSession)(nil)

func (s *fakeSession) Start(pty.StartOptions) error { return s.startErr }

func (s *fakeSession) Read([]byte) (int, error) { return 0, io.EOF }

func (s *fakeSession) Write(p []byte) (int, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	return len(p), nil
}

func (s *fakeSession) Close() error { return nil }

func (s *fakeSession) Resize(rows int, cols int) error {
	s.resizes = append(s.resizes, [2]int{rows, cols})
	return s.resizeErr
}

func (s *fakeSession) Wait() (int, error) { return 0, nil }

// A terminal request without a program starts the login shell of the node, the way a local terminal does, so the master
// never names a program that only exists on its own PC.
func TestTerminalWithoutAProgramStartsTheNodeLoginShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{Path: folder, Rows: 24, Cols: 80})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	_, err = term.Write([]byte("printf ready; exit 4\n"))
	require.NoError(t, err)
	assert.Contains(t, readAll(t, term), "ready")
	code, exited := term.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 4, code)
}

// The terminal route logs its failures under its own name, so a terminal failure is not filed under the git routes.
func TestTerminalRouteLogsItsFailuresUnderTheTerminalName(t *testing.T) {
	var logs lockedBuffer
	roots := testRoots(t)
	folder := filepath.Join(roots.Dirs()[0], "ws", "term")
	require.NoError(t, os.MkdirAll(folder, 0o750))
	handler := NewTerminalHandler(roots, slog.New(slog.NewTextHandler(&logs, nil)))

	rec := directPost(t, handler.serve, relayproto.TerminalPath, frameBytes(t, relayproto.FrameOpen, []byte("{not json")))

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, logs.String(), "relay terminal request refused")

	script := filepath.Join(folder, "broken")
	require.NoError(t, os.WriteFile(script, []byte("#!/nonexistent/interpreter\n"), 0o700))
	rec = directPost(t, handler.serve, relayproto.TerminalPath, openFrame(t, relayproto.TerminalOpen{
		Path: "ws/term", Name: script, Rows: 24, Cols: 80,
	}))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Contains(t, logs.String(), "relay terminal request failed")
	assert.NotContains(t, logs.String(), "relay request", "no route logs under the unnamed message")
}

// A program that ends is reported at once: the node does not wait for the output to be drained by a timeout, so the exit
// frame follows the program's last output without a delay.
func TestTerminalReportsAFinishedProgramWithoutADrainDelay(t *testing.T) {
	logs := &lockedBuffer{}
	node, folder := terminalNodeLogged(t, logs)
	status, body, _ := openRawTerminal(t, node, openFrame(t, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `printf done; exit 0`}, Rows: 24, Cols: 80,
	}))
	require.Equal(t, http.StatusOK, status)

	started := time.Now()
	exit := readUntilExit(t, body)

	assert.Equal(t, 0, exit.Code)
	assert.Less(t, time.Since(started), time.Second, "the exit frame came with the program's end, not after a drain timeout")
}
