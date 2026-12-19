package irelay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bigBundle returns a bundle of main that carries a file of size random-looking bytes, which git does not compress.
func bigBundle(t *testing.T, size int) []byte {
	t.Helper()
	master := newMasterRepo(t)
	commitFile(t, master, "big.bin", string(randomBytes(t, size)))
	return bundleOf(t, master, "refs/heads/main")
}

func TestGitUploadRefusesBundlesOverTheCap(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxBundleBytes = 1024
	node := startGitNodeWith(t, limits)
	data := bigBundle(t, 4096)
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})

	t.Run("declared length above the cap", func(t *testing.T) {
		status, answer := node.rawPost(t, relayproto.GitBundlePath, "1", append(frame, data...))

		assert.Equal(t, http.StatusRequestEntityTooLarge, status)
		assert.Equal(t, relayproto.CodeBundleTooLarge, answer.Code, answer.Message)
		requireNoUploads(t, node.root)
	})
	t.Run("streamed without a declared length", func(t *testing.T) {
		_, err := node.upload("proj", "refs/heads/main", data)

		requireRefusal(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeBundleTooLarge)
		requireNoUploads(t, node.root)
	})
}

func TestGitUploadRefusesWhenTheRootLacksSpace(t *testing.T) {
	roots := testRoots(t)
	handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
	handler.freeSpace = func(string) (uint64, error) { return 1024, nil }
	data := bigBundle(t, 4096)
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})

	t.Run("declared size larger than the free space", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, relayproto.GitBundlePath, bytes.NewReader(append(frame, data...)))
		rec := httptest.NewRecorder()

		handler.receiveBundle(rec, req)

		assert.Equal(t, http.StatusInsufficientStorage, rec.Code)
		requireAnswerCode(t, rec, relayproto.CodeInsufficientSpace)
		requireNoUploads(t, roots.Dirs()[0])
	})
	t.Run("size not declared: the check is skipped and the upload is accepted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, relayproto.GitBundlePath, io.MultiReader(bytes.NewReader(frame), bytes.NewReader(data)))
		req.ContentLength = -1
		rec := httptest.NewRecorder()

		handler.receiveBundle(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
}

func TestGitNodeSweepsStaleUploads(t *testing.T) {
	const staleAge = 2 * time.Hour
	writeUpload := func(t *testing.T, dir string, name string, modified time.Time) string {
		t.Helper()
		require.NoError(t, os.MkdirAll(dir, 0o750))
		file := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(file, []byte("partial"), 0o600))
		require.NoError(t, os.Chtimes(file, modified, modified))
		return file
	}

	t.Run("swept when the node starts", func(t *testing.T) {
		roots := testRoots(t)
		dir := incomingFolder(roots.Dirs()[0])
		stale := writeUpload(t, dir, "upload-crashed.bundle", time.Now().Add(-staleAge))
		fresh := writeUpload(t, dir, "upload-live.bundle", time.Now())
		other := writeUpload(t, dir, "notes.txt", time.Now().Add(-staleAge))

		NewGitHandler(roots, DefaultLimits(), discardLogger())

		assert.NoFileExists(t, stale)
		assert.FileExists(t, fresh, "an upload in progress keeps its file fresh")
		assert.FileExists(t, other, "only upload files are swept")
	})
	t.Run("swept before each upload", func(t *testing.T) {
		roots := testRoots(t)
		handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
		dir := incomingFolder(roots.Dirs()[0])
		stale := writeUpload(t, dir, "upload-left-over.bundle", time.Now().Add(-staleAge))
		master := newMasterRepo(t)
		commitFile(t, master, "a.txt", "1")
		frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})

		rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, bundleOf(t, master, "refs/heads/main")...))

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NoFileExists(t, stale)
	})
}

func TestGitUploadCutsAStalledBodyButNotASlowOne(t *testing.T) {
	limits := DefaultLimits()
	limits.UploadIdle = 300 * time.Millisecond
	node := startGitNodeWith(t, limits)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	data := bundleOf(t, master, "refs/heads/main")
	chunk := (len(data) + 3) / 4

	t.Run("a slow upload that keeps moving completes", func(t *testing.T) {
		pr, pw := io.Pipe()
		go func() {
			for start := 0; start < len(data); start += chunk {
				end := min(start+chunk, len(data))
				if _, err := pw.Write(data[start:end]); err != nil {
					_ = pw.CloseWithError(err) //nolint:errcheck // the pipe is already broken
					return
				}
				time.Sleep(150 * time.Millisecond) // longer in total than UploadIdle, shorter between chunks
			}
			_ = pw.Close() //nolint:errcheck // closing the writer cannot fail
		}()

		result, err := node.uploadFrom(context.Background(), "slow", "refs/heads/main", pr)

		require.NoError(t, err)
		assert.NotEmpty(t, result.Sha)
	})
	t.Run("a body that stops moving is cut and leaves no file", func(t *testing.T) {
		pr, pw := io.Pipe()
		done := make(chan struct{})
		go func() {
			_, _ = pw.Write(data[:chunk]) //nolint:errcheck // the upload is cut; the rest is never sent
			<-done
			_ = pw.Close() //nolint:errcheck // the upload is over
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := node.uploadFrom(ctx, "stalled", "refs/heads/main", pr)
		close(done)

		requireRefusal(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
		requireNoUploads(t, node.root)
	})
}

// requireAnswerCode asserts the protocol code of a recorded refusal.
func requireAnswerCode(t *testing.T, rec *httptest.ResponseRecorder, code relayproto.ErrorCode) {
	t.Helper()
	var answer relayproto.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer), rec.Body.String())
	assert.Equal(t, code, answer.Code, answer.Message)
}

func randomBytes(t *testing.T, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	_, err := io.ReadFull(rand.Reader, data)
	require.NoError(t, err)
	return data
}
