package irelay

import (
	"bytes"
	"encoding/binary"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
)

// rawFrame is a bundle header frame written the way the wire carries it: a 4-byte length and the JSON. A test uses it to
// declare a size in the header, and to send the frame an older master sends, which has no size.
func rawFrame(t *testing.T, header string) []byte {
	t.Helper()
	frame := make([]byte, 4, 4+len(header))
	binary.BigEndian.PutUint32(frame, uint32(len(header)))
	return append(frame, header...)
}

// countingReader counts the bytes read from it, so a test can tell whether the node read a body it refused.
type countingReader struct {
	r     io.Reader
	reads int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.reads += int64(n)
	return n, err
}

// unknownLengthUpload is an upload request whose length the transport does not know, as a streaming master sends it.
func unknownLengthUpload(frame []byte, body io.Reader) *http.Request {
	req := httptest.NewRequest(http.MethodPost, relayproto.GitBundlePath, io.MultiReader(bytes.NewReader(frame), body))
	req.ContentLength = -1
	return req
}

// TestGitUploadRefusesADeclaredSizeTheRootCannotHold pins that a size the master declares in the frame is checked
// before any byte is read, even when the transport does not carry a length.
func TestGitUploadRefusesADeclaredSizeTheRootCannotHold(t *testing.T) {
	roots := testRoots(t)
	handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
	handler.freeSpace = func(string) (uint64, error) { return 1024, nil }
	data := bigBundle(t, 4096)
	frame := rawFrame(t, `{"repo":"proj","ref":"refs/heads/main","size":`+strconv.Itoa(len(data))+`}`)
	body := &countingReader{r: bytes.NewReader(data)}
	rec := httptest.NewRecorder()

	handler.receiveBundle(rec, unknownLengthUpload(frame, body))

	assert.Equal(t, http.StatusInsufficientStorage, rec.Code, rec.Body.String())
	requireAnswerCode(t, rec, relayproto.CodeInsufficientSpace)
	assert.Zero(t, body.reads, "the node refuses before it reads the body")
	requireNoUploads(t, roots.Dirs()[0])
}

// TestGitUploadRefusesADeclaredSizeAboveTheCapBeforeTheBody pins the early 413 for a declared size with no length.
func TestGitUploadRefusesADeclaredSizeAboveTheCapBeforeTheBody(t *testing.T) {
	roots := testRoots(t)
	limits := DefaultLimits()
	limits.MaxBundleBytes = 1024
	handler := NewGitHandler(roots, limits, discardLogger())
	data := bigBundle(t, 4096)
	frame := rawFrame(t, `{"repo":"proj","ref":"refs/heads/main","size":`+strconv.Itoa(len(data))+`}`)
	body := &countingReader{r: bytes.NewReader(data)}
	rec := httptest.NewRecorder()

	handler.receiveBundle(rec, unknownLengthUpload(frame, body))

	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
	requireAnswerCode(t, rec, relayproto.CodeBundleTooLarge)
	assert.Zero(t, body.reads, "the node refuses before it reads the body")
	requireNoUploads(t, roots.Dirs()[0])
}

// TestGitUploadDeclaredSizesStayExactAtTheLargestCap pins that the largest cap a node accepts keeps the declared size
// checks exact: a declared size within the free space is accepted, and one beyond it is refused with 507.
func TestGitUploadDeclaredSizesStayExactAtTheLargestCap(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxBundleBytes = maxBundleBytesCeiling
	roots := testRoots(t)
	handler := NewGitHandler(roots, limits, discardLogger())
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	data := bundleOf(t, master, "refs/heads/main")
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main", Size: int64(len(data))})

	t.Run("declared size beyond the free space is refused", func(t *testing.T) {
		// Upload and import need twice the declared size, so this much free space cannot hold it.
		handler.freeSpace = func(string) (uint64, error) { return uint64(len(data)), nil }

		rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, data...))

		assert.Equal(t, http.StatusInsufficientStorage, rec.Code, rec.Body.String())
		requireAnswerCode(t, rec, relayproto.CodeInsufficientSpace)
		requireNoUploads(t, roots.Dirs()[0])
	})
	t.Run("declared size within the free space is accepted", func(t *testing.T) {
		handler.freeSpace = func(string) (uint64, error) { return math.MaxUint64, nil }

		rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, data...))

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
}

// TestGitUploadMapsADiskFullWriteToInsufficientSpace pins that a full disk while the bundle streams is answered as
// insufficient_space, not as an invalid request, and that the partial file is removed.
func TestGitUploadMapsADiskFullWriteToInsufficientSpace(t *testing.T) {
	disk := diskFullError()
	if disk == nil {
		t.Skip("disk-full errors are not mapped on this platform")
	}
	roots := testRoots(t)
	handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
	handler.copyBody = func(dst io.Writer, src io.Reader) (int64, error) {
		written, err := io.CopyN(dst, src, 512)
		if err != nil {
			return written, err
		}
		return written, &fs.PathError{Op: "write", Path: "upload", Err: disk}
	}
	data := bigBundle(t, 4096)
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})
	rec := httptest.NewRecorder()

	handler.receiveBundle(rec, unknownLengthUpload(frame, bytes.NewReader(data)))

	assert.Equal(t, http.StatusInsufficientStorage, rec.Code, rec.Body.String())
	requireAnswerCode(t, rec, relayproto.CodeInsufficientSpace)
	requireNoUploads(t, roots.Dirs()[0])
}
