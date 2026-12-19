package relayproto_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// receivedUpload is what the node sees of one upload: the Content-Length the transport carried, -1 when unknown, the
// size the frame declared, 0 when it declared none, and the bundle bytes that followed the frame.
type receivedUpload struct {
	length   int64
	declared int64
	body     []byte
}

// startBundleNode serves the bundle route over HTTP/2 with the pinned mutual TLS, as irelay does. Each upload is sent on
// seen before the node answers.
func startBundleNode(t *testing.T, seen chan<- receivedUpload) (string, *http.Client) {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+relayproto.GitBundlePath, func(w http.ResponseWriter, r *http.Request) {
		header, err := relayproto.ReadBundleFrame(r.Body)
		if err != nil {
			relayproto.WriteError(w, http.StatusBadRequest, relayproto.CodeInvalidRequest, err.Error())
			return
		}
		body, _ := io.ReadAll(r.Body) //nolint:errcheck // a cut body shows in the comparison of the test
		seen <- receivedUpload{length: r.ContentLength, declared: header.Size, body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"repo":"proj","ref":"refs/heads/main","sha":"0123"}`)) //nolint:errcheck // the test client reads it
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, relayproto.NewClient(master, node.Fingerprint)
}

// TestUploadBundleDeclaresTheLengthOfAKnownBundle pins that the master sends a Content-Length and declares the size in
// the frame whenever the bundle size is known (in memory or a file on disk), and streams with neither otherwise.
func TestUploadBundleDeclaresTheLengthOfAKnownBundle(t *testing.T) {
	data := []byte("BUNDLE-BYTES-0123456789")
	header := relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"}
	// The frame the master sends for a known bundle declares its size, so the expected length counts that frame.
	frame, err := relayproto.EncodeBundleFrame(relayproto.BundleHeader{Repo: header.Repo, Ref: header.Ref, Size: int64(len(data))})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "proj.bundle")
	require.NoError(t, os.WriteFile(file, data, 0o600))
	disk, err := os.Open(file)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, disk.Close()) })
	whole := int64(len(frame) + len(data))

	tests := []struct {
		name string
		body io.Reader
		want receivedUpload
	}{
		{name: "in memory", body: bytes.NewReader(data), want: receivedUpload{length: whole, declared: int64(len(data)), body: data}},
		{name: "file on disk", body: disk, want: receivedUpload{length: whole, declared: int64(len(data)), body: data}},
		{name: "unknown length streams with neither", body: io.MultiReader(bytes.NewReader(data)), want: receivedUpload{length: -1, body: data}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen := make(chan receivedUpload, 1)
			url, client := startBundleNode(t, seen)

			_, err := relayproto.UploadBundle(context.Background(), client, url, header, tt.body)

			require.NoError(t, err)
			assert.Equal(t, tt.want, <-seen)
		})
	}
}

// TestUploadBundleSizesAPartlyReadFileFromItsOffset pins that a file the caller has already read from declares and sends
// only the bytes left after its current offset, not the size of the whole file.
func TestUploadBundleSizesAPartlyReadFileFromItsOffset(t *testing.T) {
	data := []byte("HEAD-BUNDLE-BYTES-0123456789")
	const read = 5
	rest := data[read:]
	file := filepath.Join(t.TempDir(), "proj.bundle")
	require.NoError(t, os.WriteFile(file, data, 0o600))
	header := relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"}
	// openAt returns the file positioned past its first read bytes, as a caller that has read a prefix leaves it.
	openAt := func(t *testing.T) *os.File {
		t.Helper()
		disk, err := os.Open(file)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, disk.Close()) })
		_, err = disk.Seek(read, io.SeekStart)
		require.NoError(t, err)
		return disk
	}

	t.Run("the remaining bytes are declared, sent and framed", func(t *testing.T) {
		frame, err := relayproto.EncodeBundleFrame(relayproto.BundleHeader{Repo: header.Repo, Ref: header.Ref, Size: int64(len(rest))})
		require.NoError(t, err)
		seen := make(chan receivedUpload, 1)
		url, client := startBundleNode(t, seen)

		_, err = relayproto.UploadBundle(context.Background(), client, url, header, openAt(t))

		require.NoError(t, err)
		assert.Equal(t, receivedUpload{length: int64(len(frame) + len(rest)), declared: int64(len(rest)), body: rest}, <-seen)
	})
	t.Run("a declared size of the whole file is refused before anything is sent", func(t *testing.T) {
		_, err := relayproto.UploadBundle(context.Background(), http.DefaultClient, "https://127.0.0.1:1",
			relayproto.BundleHeader{Repo: header.Repo, Ref: header.Ref, Size: int64(len(data))}, openAt(t))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})
}

// TestUploadBundleRefusesADeclaredSizeTheBundleDoesNotHave pins that a size the frame would declare wrongly is refused
// before anything is sent: the client is never dialled.
func TestUploadBundleRefusesADeclaredSizeTheBundleDoesNotHave(t *testing.T) {
	_, err := relayproto.UploadBundle(context.Background(), http.DefaultClient, "https://127.0.0.1:1",
		relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main", Size: 5}, bytes.NewReader([]byte("0123456789")))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not match")
}
