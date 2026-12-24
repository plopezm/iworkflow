package irelay

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"iworkflow/internal/core/relayproto"
)

// uploadPattern names the files an upload is written to while it streams. Only files named like this are swept.
const uploadPattern string = "upload-*" + bundleSuffix

// sweepStaleUploads removes the upload files under dir that were last written more than ttl before now. A missing
// folder has nothing to sweep. Only regular files named like an upload are removed.
func sweepStaleUploads(dir string, now time.Time, ttl time.Duration) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the upload folder: %w", err)
	}
	var failures []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if matched, _ := filepath.Match(uploadPattern, entry.Name()); !matched { //nolint:errcheck // the pattern is constant and valid
			continue
		}
		info, err := entry.Info()
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if now.Sub(info.ModTime()) <= ttl {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// sweepIncoming sweeps the upload folder of the first root. It runs when the node starts and before each upload. A
// failure is logged, never answered: a stale file must not block the upload that is asking for room.
func (h *GitHandler) sweepIncoming(now time.Time) {
	dir, err := h.roots.Resolve(incomingRel)
	if err != nil {
		h.logger.Warn("cannot locate the upload folder to sweep", "err", err)
		return
	}
	if err := sweepStaleUploads(dir, now, h.limits.IncomingTTL); err != nil {
		h.logger.Warn("cannot sweep stale uploads", "err", err)
	}
}

// idleReader ends a read that stops moving. Each read pushes the connection's read deadline out by idle, so an
// upload may take as long as it needs while it keeps sending, and is cut only after idle of silence. Connections that
// do not support deadlines are read without one.
type idleReader struct {
	r    io.Reader
	rc   *http.ResponseController
	idle time.Duration
}

func (i *idleReader) Read(p []byte) (int, error) {
	_ = i.rc.SetReadDeadline(time.Now().Add(i.idle)) //nolint:errcheck // a connection without deadlines reads without one
	return i.r.Read(p)                               //nolint:wrapcheck // io.Copy compares the error with io.EOF, so it must reach the caller unwrapped
}

// readCounter counts the bytes read through it. Once the frame is read, read is the frame's exact size, which is what
// the body length the transport reports is measured against.
type readCounter struct {
	r    io.Reader
	read int64
}

func (c *readCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err //nolint:wrapcheck // the reader's error reaches the caller unwrapped, as idleReader does
}

// declaredSize returns the bundle size an upload declares, or -1 when the node cannot know it. The frame's size is the
// master's declaration and wins. Without one, a body length the transport carries is the frame plus the bundle, so the
// frame's bytes are taken off it. A body with no length is unknown.
func declaredSize(header relayproto.BundleHeader, contentLength int64, frameBytes int64) int64 {
	switch {
	case header.Size > 0:
		return header.Size
	case contentLength >= 0 && contentLength >= frameBytes:
		return contentLength - frameBytes
	}
	return -1
}

// stop clears the idle deadline once the body is no longer read, so the phases after the upload are not cut by it.
func (i *idleReader) stop() {
	_ = i.rc.SetReadDeadline(time.Time{}) //nolint:errcheck // a connection without deadlines has none to clear
}

// errSizeMismatch reports a body that does not hold the bytes its frame declared.
var errSizeMismatch error = errors.New("the bundle body does not match its declared size")

// checkDeclaredBody refuses a body that does not hold exactly the declared bytes. A body that ended before the declared
// size is short by the count the copy returned. A body that reached it is probed for one more byte: the probe is read and
// dropped, never stored, so a longer body is told apart from an exact one. A failed read is returned as it is.
func checkDeclaredBody(body io.Reader, declared int64, written int64) error {
	if written < declared {
		return errSizeMismatch
	}
	var probe [1]byte
	_, err := io.ReadFull(body, probe[:])
	switch {
	case err == nil:
		return errSizeMismatch
	case errors.Is(err, io.EOF):
		return nil
	default:
		return err //nolint:wrapcheck // the read error reaches the caller unwrapped, as idleReader does
	}
}

// sizeMismatch refuses a body that does not hold the bytes its header declared.
func sizeMismatch(declared int64) *apiError {
	return newAPIError(http.StatusUnprocessableEntity, relayproto.CodeBundleSizeMismatch, "the bundle does not hold the %d bytes it declared", declared)
}

// checkSpace refuses an upload the root has no room for, when its size is declared. The upload needs its own file
// and about as much again for the objects git writes when it imports it. A size or free space the node cannot read
// is not a refusal: the streamed size cap still bounds the file.
func (h *GitHandler) checkSpace(dir string, declared int64) error {
	if declared < 0 {
		return nil
	}
	free, err := h.freeSpace(dir)
	if errors.Is(err, errSpaceUnknown) {
		return nil
	}
	if err != nil {
		h.logger.Warn("cannot read the free space of the upload folder", "err", err)
		return nil
	}
	if free < uint64(declared)*uint64(spaceFactor) {
		return newAPIError(http.StatusInsufficientStorage, relayproto.CodeInsufficientSpace, "the node has too little free space for this bundle")
	}
	return nil
}
