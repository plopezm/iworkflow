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

// frameBudget is the most a bundle header frame adds to an upload: a 4-byte length prefix and the bounded JSON.
const frameBudget int64 = 4 + int64(relayproto.MaxBundleFrameBytes)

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

// stop clears the idle deadline once the body is no longer read, so the phases after the upload are not cut by it.
func (i *idleReader) stop() {
	_ = i.rc.SetReadDeadline(time.Time{}) //nolint:errcheck // a connection without deadlines has none to clear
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
