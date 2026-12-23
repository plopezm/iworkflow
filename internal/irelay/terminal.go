package irelay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"iworkflow/internal/core/env"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay/pty"
)

const (
	// outputDrainTimeout bounds how long the output of a program that already exited may still be read. A program whose
	// child keeps the terminal open is stopped after it, so the stream always ends.
	outputDrainTimeout time.Duration = 2 * time.Second

	// inputStopTimeout bounds how long the handler waits for the input reader once the stream is over.
	inputStopTimeout time.Duration = 2 * time.Second

	// terminalExitGrace bounds how long a failed write or resize waits for the program's exit before it counts as a refusal.
	// The exit is reported when the program is reaped, which can lag the exit, so a write that fails because the program
	// just exited is not refused.
	terminalExitGrace time.Duration = 2 * time.Second
)

// TerminalHandler serves the terminal streams of the node. Each stream runs one program on a pseudo terminal, in a folder
// inside the roots. The program is the one the master names: the master is trusted by the pinned mutual TLS, and the
// node lets it choose the program but never the folder outside its roots.
type TerminalHandler struct {
	roots      Roots
	logger     *slog.Logger
	newSession func() pty.Session
	// exitGrace is how long a failed write or resize waits for the program's exit; see terminalExitGrace.
	exitGrace time.Duration
	// hooks are the hook settings files of the launches running on this node.
	hooks hookFiles
	// programs resolves the program a launch names: the operator's override first, then the PATH.
	programs Programs
}

// NewTerminalHandler returns the terminal routes of a node that serves roots.
func NewTerminalHandler(roots Roots, logger *slog.Logger) *TerminalHandler {
	return &TerminalHandler{roots: roots, logger: logger, newSession: pty.NewSession, exitGrace: terminalExitGrace}
}

// Mount registers the terminal route on mux, behind the protocol version check.
func (h *TerminalHandler) Mount(mux *http.ServeMux) {
	mux.Handle("POST "+relayproto.TerminalPath, relayproto.RequireVersion(http.HandlerFunc(h.serve)))
}

// serve runs one terminal stream. Everything that can be refused is checked and the program is started before the 200
// is written, so a refusal keeps its status. After that the stream runs in both directions until the program exits, the
// master goes away, or the node refuses a frame of the master.
func (h *TerminalHandler) serve(w http.ResponseWriter, r *http.Request) {
	open, folder, err := h.open(r)
	if err != nil {
		writeFailure(h.logger, routeTerminal, w, r, err)
		return
	}
	if open.Name != "" && !h.programs.Available(open.Name) {
		writeFailure(h.logger, routeTerminal, w, r, newAPIError(http.StatusUnprocessableEntity, relayproto.CodeProgramNotFound, "el programa %s no está instalado en este nodo: instálalo o configúralo en el nodo", open.Name))
		return
	}
	hook, err := h.hookArgs(open)
	if err != nil {
		writeFailure(h.logger, routeTerminal, w, r, err)
		return
	}
	// The hook files of this launch are its own: they are removed when the launch ends, whatever the way it ends, and only then.
	defer h.releaseHook(open.Name, hook.files)
	session := h.newSession()
	defer session.Close() //nolint:errcheck // a program that is gone has nothing left to stop
	args := append(append([]string(nil), hook.args...), open.Args...)
	program := open.Name
	if path, ok := h.programs.Override(open.Name); ok {
		program = path
	}
	if err := session.Start(pty.StartOptions{Name: program, Args: args, Dir: folder, Env: launchEnv(hook.env), Rows: open.Rows, Cols: open.Cols}); err != nil {
		writeFailure(h.logger, routeTerminal, w, r, fmt.Errorf("start the terminal program %s: %w", open.Name, err))
		return
	}
	// The program runs: only now the events file of the task is created, and never truncated (see confirmHook).
	if err := h.confirmHook(open); err != nil {
		_ = session.Close() //nolint:errcheck // the launch is refused; the close error is not the answer
		writeFailure(h.logger, routeTerminal, w, r, err)
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex() //nolint:errcheck // HTTP/2 is always full duplex; HTTP/1.1 peers are refused by the pin
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush() //nolint:errcheck // the peer may be gone; the stream ends on its own then

	// A master that goes away stops the program. The request context ends when the stream does, so this goroutine
	// ends with the handler as well.
	go func() {
		<-r.Context().Done()
		_ = session.Close() //nolint:errcheck // stopping is best effort; the program is reaped either way
	}()

	programDone := make(chan struct{})
	refused := make(chan error, 1)
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		if err := h.pumpInput(r.Body, session, programDone); err != nil {
			h.logger.Warn("terminal input refused, the session ends", "name", open.Name, "err", err.Error())
			refused <- err
			_ = session.Close() //nolint:errcheck // the session ends with the refusal; the close error is not the answer
		}
	}()

	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		h.pumpOutput(w, rc, session)
	}()

	code, _ := session.Wait() // -1 when the program was killed or could not be reaped
	close(programDone)
	select {
	case <-outputDone:
	case <-time.After(outputDrainTimeout):
		_ = session.Close() //nolint:errcheck // unblocks the output reader; the close error is not the answer
		<-outputDone
	}
	select {
	case reason := <-refused:
		h.refuse(w, rc, reason)
	default:
		h.finish(w, rc, code)
	}
	// After a normal exit the master may keep its input open, and the read waits on that body. The read deadline of the
	// request ends the read now, so the handler does not wait for the master; the bounded wait below only guards a read
	// that the deadline did not reach.
	_ = rc.SetReadDeadline(time.Now()) //nolint:errcheck // the bounded wait below still applies when the deadline is not supported
	select {
	case <-inputDone:
	case <-time.After(inputStopTimeout):
		h.logger.Warn("terminal input did not stop after the program ended", "name", open.Name)
	}
}

// launchEnv is the environment of a program the hook of a launch adds variables to: the node's own environment with them at
// its end, so a variable of the hook wins over one of the node. With no hook variables the program inherits the node's
// environment as it is (a nil list).
func launchEnv(extra []string) []string {
	if len(extra) == 0 {
		return nil
	}
	return append(os.Environ(), extra...)
}

// open reads the first frame, which must be the terminal request, and checks it. It returns the request and the folder
// the program starts in.
func (h *TerminalHandler) open(r *http.Request) (relayproto.TerminalOpen, string, error) {
	frame, err := relayproto.ReadFrame(r.Body)
	if err != nil {
		return relayproto.TerminalOpen{}, "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the terminal request is missing or malformed").withCause(err)
	}
	if frame.Kind != relayproto.FrameOpen {
		return relayproto.TerminalOpen{}, "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the stream must open with the terminal request")
	}
	var open relayproto.TerminalOpen
	if err := json.Unmarshal(frame.Payload, &open); err != nil {
		return relayproto.TerminalOpen{}, "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the terminal request is malformed").withCause(err)
	}
	if open.Name == "" && len(open.Args) > 0 {
		// Arguments name a program: without one they cannot be given to any shell, so the request is refused rather than
		// opening a shell that silently drops them.
		return relayproto.TerminalOpen{}, "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the terminal arguments need a program to run")
	}
	if open.Name == "" {
		// No program named: the node's own login shell, as a local terminal starts it. The master never names a shell of
		// its own PC, because that path does not exist here.
		flavor := env.NativeFlavor()
		open.Name, open.Args = flavor.SelectShell(os.Getenv("SHELL")), flavor.InteractiveArgs()
	}
	if !validSize(open.Rows) || !validSize(open.Cols) {
		return relayproto.TerminalOpen{}, "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the window size %dx%d is out of range", open.Cols, open.Rows)
	}
	folder, err := h.folder(open.Path)
	if err != nil {
		return relayproto.TerminalOpen{}, "", err
	}
	return open, folder, nil
}

// folder resolves the folder the program starts in. The root itself and the cache folder are not starting points.
func (h *TerminalHandler) folder(rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the terminal folder must name a folder inside a root")
	}
	target, err := h.roots.Resolve(rel)
	if err != nil {
		return "", mapResolveError(err)
	}
	cacheHome, err := h.roots.Resolve(cacheDirName)
	if err != nil {
		return "", mapResolveError(err)
	}
	if within(cacheHome, target) {
		return "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s is inside the node cache, which is reserved", rel)
	}
	if !isDir(target) {
		return "", newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a folder of this node", rel)
	}
	return target, nil
}

// pumpOutput sends the output of the program as frames, in order, until the program's output ends.
func (h *TerminalHandler) pumpOutput(w io.Writer, rc *http.ResponseController, session pty.Session) {
	buf := make([]byte, relayproto.MaxFramePayload)
	for {
		n, err := session.Read(buf)
		if n > 0 {
			if werr := relayproto.WriteFrame(w, relayproto.FrameOutput, buf[:n]); werr != nil {
				return
			}
			_ = rc.Flush() //nolint:errcheck // the peer may be gone; the next write reports it
		}
		if err != nil {
			return
		}
	}
}

// errMalformedResize refuses a resize frame that is not JSON or names a window size out of range.
var errMalformedResize error = errors.New("the window size is malformed or out of range")

// pumpInput applies the input and the resizes of the master until the stream ends. It returns nil when the stream ends
// on its own: the master closed it, the handler ended the read, or the program has already exited. It returns an error
// for a frame the node does not accept, and for input or a resize the program refuses while it still runs; the caller
// ends the session with that error.
func (h *TerminalHandler) pumpInput(body io.Reader, session pty.Session, programDone <-chan struct{}) error {
	for {
		frame, err := relayproto.ReadFrame(body)
		if err != nil {
			if errors.Is(err, relayproto.ErrBadStreamFrame) {
				return fmt.Errorf("read the input: %w", err)
			}
			return nil
		}
		switch frame.Kind {
		case relayproto.FrameInput:
			if _, err := session.Write(frame.Payload); err != nil {
				return refusedWhileRunning(programDone, h.exitGrace, fmt.Errorf("write the input to the program: %w", err))
			}
		case relayproto.FrameResize:
			var size relayproto.TerminalResize
			if err := json.Unmarshal(frame.Payload, &size); err != nil || !validSize(size.Rows) || !validSize(size.Cols) {
				return errMalformedResize
			}
			if err := session.Resize(size.Rows, size.Cols); err != nil {
				return refusedWhileRunning(programDone, h.exitGrace, fmt.Errorf("resize the program: %w", err))
			}
		default:
			return fmt.Errorf("frame kind %d is not an input of a terminal", frame.Kind)
		}
	}
}

// refusedWhileRunning returns err while the program still runs. Once it has exited, a write or a resize that fails is the
// normal end of the session, not a refusal, so it returns nil. The exit is reported when the program is reaped, which can
// come after the failed write: the failure therefore waits up to grace for the exit before it is taken as a refusal.
func refusedWhileRunning(programDone <-chan struct{}, grace time.Duration, err error) error {
	select {
	case <-programDone:
		return nil
	default:
	}
	if grace <= 0 {
		return err
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-programDone:
		return nil
	case <-timer.C:
		return err
	}
}

// refuse ends a session the node stopped because the master sent a frame it does not accept. The reason is written to the
// terminal first. The stream then ends without the exit frame, which is how the master tells a refused session from a
// finished one: an end without an exit code is an error to it.
func (h *TerminalHandler) refuse(w io.Writer, rc *http.ResponseController, reason error) {
	message := fmt.Sprintf("\r\nirelay: the node refused the input and ends the session: %s\r\n", reason)
	if err := relayproto.WriteFrame(w, relayproto.FrameOutput, []byte(message)); err != nil {
		h.logger.Debug("terminal refusal not delivered", "err", err.Error())
		return
	}
	_ = rc.Flush() //nolint:errcheck // the stream ends with the handler either way
}

// finish sends the exit code, the last frame of the stream.
func (h *TerminalHandler) finish(w io.Writer, rc *http.ResponseController, code int) {
	payload, err := json.Marshal(relayproto.TerminalExit{Code: code})
	if err != nil {
		return
	}
	if err := relayproto.WriteFrame(w, relayproto.FrameExit, payload); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		h.logger.Debug("terminal exit not delivered", "err", err.Error())
		return
	}
	_ = rc.Flush() //nolint:errcheck // the stream ends with the handler either way
}

func validSize(n int) bool {
	return n >= relayproto.MinTerminalSize && n <= relayproto.MaxTerminalSize
}
