package irelay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
)

// codeBundleSizeMismatch is the protocol code of a body that does not hold the size its frame declared. The tests spell
// it out, so the wire contract is pinned and not only the constant that names it.
const codeBundleSizeMismatch relayproto.ErrorCode = "bundle_size_mismatch"

// TestGitUploadRefusesABodyThatDisagreesWithItsDeclaredSize pins that the streamed bytes must match the declared size. A
// body longer than declared stores exactly the declared bytes and is refused; a shorter one is refused. Neither leaves a
// file behind, and neither reaches the cache.
func TestGitUploadRefusesABodyThatDisagreesWithItsDeclaredSize(t *testing.T) {
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	data := bundleOf(t, master, "refs/heads/main")
	size := int64(len(data))

	t.Run("body larger than declared stores the declared bytes only and is refused", func(t *testing.T) {
		roots := testRoots(t)
		handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
		var stored int64
		handler.copyBody = func(dst io.Writer, src io.Reader) (int64, error) {
			n, err := io.Copy(dst, src)
			stored = n
			return n, err
		}
		declared := size - 10
		frame := rawFrame(t, `{"repo":"proj","ref":"refs/heads/main","size":`+strconv.FormatInt(declared, 10)+`}`)
		body := &countingReader{r: bytes.NewReader(data)}
		rec := httptest.NewRecorder()

		handler.receiveBundle(rec, unknownLengthUpload(frame, body))

		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		requireAnswerCode(t, rec, codeBundleSizeMismatch)
		assert.Equal(t, declared, stored, "the node stores no byte past the declared size")
		assert.LessOrEqual(t, body.reads, declared+1, "the node reads at most one byte past the declared size")
		requireNoUploads(t, roots.Dirs()[0])
	})
	t.Run("body shorter than declared is refused and leaves no file", func(t *testing.T) {
		roots := testRoots(t)
		handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
		frame := rawFrame(t, `{"repo":"proj","ref":"refs/heads/main","size":`+strconv.FormatInt(size+10, 10)+`}`)
		rec := httptest.NewRecorder()

		handler.receiveBundle(rec, unknownLengthUpload(frame, bytes.NewReader(data)))

		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		requireAnswerCode(t, rec, codeBundleSizeMismatch)
		requireNoUploads(t, roots.Dirs()[0])
	})
	t.Run("over the wire, a declared size that disagrees with the body is refused both ways", func(t *testing.T) {
		node := startGitNodeWith(t, DefaultLimits())

		for _, declared := range []int64{size - 10, size + 10} {
			frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main", Size: declared})
			status, answer := node.rawPost(t, relayproto.GitBundlePath, currentVersion(), append(frame, data...))

			assert.Equal(t, http.StatusUnprocessableEntity, status, answer.Message)
			assert.Equal(t, codeBundleSizeMismatch, answer.Code, answer.Message)
			requireNoUploads(t, node.root)
		}
	})
}
