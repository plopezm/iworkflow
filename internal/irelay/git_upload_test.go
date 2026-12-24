package irelay

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		status, answer := node.rawPost(t, relayproto.GitBundlePath, currentVersion(), append(frame, data...))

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

// TestGitUploadKeepsAPostUploadPhaseLongerThanTheIdleCap pins that UploadIdle governs the upload only: a bundle that
// arrives in full and then takes longer than UploadIdle to verify and import still succeeds, over h2 and HTTP/1.1.
func TestGitUploadKeepsAPostUploadPhaseLongerThanTheIdleCap(t *testing.T) {
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	data := bundleOf(t, master, "refs/heads/main")
	limits := DefaultLimits()
	limits.UploadIdle = 300 * time.Millisecond
	slowGit(t)

	t.Run("over h2 as production serves", func(t *testing.T) {
		_, err := startGitNodeWith(t, limits).upload("late", "refs/heads/main", data)

		require.NoError(t, err)
	})
	t.Run("over HTTP/1.1", func(t *testing.T) {
		node := startHTTP1GitNode(t, limits)
		frame := frameOf(t, relayproto.BundleHeader{Repo: "late", Ref: "refs/heads/main"})

		status, answer := node.rawPost(t, relayproto.GitBundlePath, currentVersion(), append(frame, data...))

		assert.Equal(t, http.StatusOK, status, answer.Message)
		assert.True(t, gitOK(node.cache("late"), "show-ref", "--verify", "--quiet", "refs/relay/late/heads/main"))
	})
}

// slowGit makes bundle and fetch commands sleep a second before the real git runs, so the git phase after an upload
// outlasts a short UploadIdle. It is a shell script placed first on PATH, so it is Unix-only.
func slowGit(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the slow git is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case $a in bundle|fetch) sleep 1 ;; esac; done\nexec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)) //nolint:gosec // the test's own executable script
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// startHTTP1GitNode is startGitNodeWith served and dialled over HTTP/1.1 only. ServeListener offers h2, which
// relayproto.UploadBundle requires, so this node keeps the same pinned TLS and drops the h2 offer.
func startHTTP1GitNode(t *testing.T, limits Limits) gitNode {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	root := realDir(t)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	serverTLS := relayproto.ServerTLS(node, master.Fingerprint)
	serverTLS.NextProtos = nil
	clientTLS := relayproto.ClientTLS(master, node.Fingerprint)
	clientTLS.NextProtos = nil
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	handler, err := NewHandler(node, roots, limits, NewEventHub(discardLogger()), discardLogger())
	require.NoError(t, err)
	srv := &http.Server{Handler: handler, TLSConfig: serverTLS}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(tls.NewListener(ln, serverTLS)) }()
	t.Cleanup(func() {
		assert.NoError(t, srv.Close())
		assert.ErrorIs(t, <-serveErr, http.ErrServerClosed)
	})
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: clientTLS}}
	return gitNode{url: "https://" + ln.Addr().String(), root: root, client: client}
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
