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
)

// TerminalHandler serves the terminal streams of the node. Each stream runs one program on a pseudo terminal, in a folder
// inside the roots. The program is the one the master names: the master is trusted by the pinned mutual TLS, and the
// node lets it choose the program but never the folder outside its roots.
type TerminalHandler struct {
	roots      Roots
	logger     *slog.Logger
	newSession func() pty.Session
}

// NewTerminalHandler returns the terminal routes of a node that serves roots.
func NewTerminalHandler(roots Roots, logger *slog.Logger) *TerminalHandler {
	return &TerminalHandler{roots: roots, logger: logger, newSession: pty.NewSession}
}

// Mount registers the terminal route on mux, behind the protocol version check.
func (h *TerminalHandler) Mount(mux *http.ServeMux) {
	mux.Handle("POST "+relayproto.TerminalPath, relayproto.RequireVersion(http.HandlerFunc(h.serve)))
}

// serve runs one terminal stream. Everything that can be refused is checked and the program is started before the 200
// is written, so a refusal keeps its status. After that the stream runs in both directions until the program exits or
// the master goes away.
func (h *TerminalHandler) serve(w http.ResponseWriter, r *http.Request) {
	open, folder, err := h.open(r)
	if err != nil {
		writeFailure(h.logger, w, r, err)
		return
	}
	if open.Name != "" && !programAvailable(open.Name) {
		writeFailure(h.logger, w, r, newAPIError(http.StatusUnprocessableEntity, relayproto.CodeProgramNotFound, "el programa %s no está instalado en este nodo: instálalo o configúralo en el nodo", open.Name))
		return
	}
	hookArgs, err := h.hookArgs(open)
	if err != nil {
		writeFailure(h.logger, w, r, err)
		return
	}
	session := h.newSession()
	defer session.Close() //nolint:errcheck // a program that is gone has nothing left to stop
	args := append(append([]string(nil), hookArgs...), open.Args...)
	if err := session.Start(pty.StartOptions{Name: open.Name, Args: args, Dir: folder, Rows: open.Rows, Cols: open.Cols}); err != nil {
		writeFailure(h.logger, w, r, fmt.Errorf("start the terminal program %s: %w", open.Name, err))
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

	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		h.pumpInput(r.Body, session)
	}()

	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		h.pumpOutput(w, rc, session)
	}()

	code, _ := session.Wait() // -1 when the program was killed or could not be reaped
	select {
	case <-outputDone:
	case <-time.After(outputDrainTimeout):
		_ = session.Close() //nolint:errcheck // unblocks the output reader; the close error is not the answer
		<-outputDone
	}
	h.finish(w, rc, code)
	select {
	case <-inputDone:
	case <-time.After(inputStopTimeout):
		h.logger.Warn("terminal input did not stop after the program ended", "name", open.Name)
	}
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

// pumpInput applies the input and the resizes of the master until the stream ends or a frame is not one it accepts.
func (h *TerminalHandler) pumpInput(body io.Reader, session pty.Session) {
	for {
		frame, err := relayproto.ReadFrame(body)
		if err != nil {
			return
		}
		switch frame.Kind {
		case relayproto.FrameInput:
			if _, err := session.Write(frame.Payload); err != nil {
				return
			}
		case relayproto.FrameResize:
			var size relayproto.TerminalResize
			if err := json.Unmarshal(frame.Payload, &size); err != nil || !validSize(size.Rows) || !validSize(size.Cols) {
				return
			}
			if err := session.Resize(size.Rows, size.Cols); err != nil {
				return
			}
		default:
			return
		}
	}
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
