package tasks_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/relayproto/relayprototest"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
)

// The master never sends a credential to a node (S9, S14). This test runs a real round trip against an in-process node
// (bundle upload, worktree create, terminal open with input and a resize, event stream read), with a canary secret in the
// master's environment and in its git configuration. It then checks every byte the master had sent by the time of the scan:
// the target, the headers and the body of each request, including the terminal frames written after the open request. The
// node's output and events are not checked: they travel node to master, and the master sends nothing else on them.

// credRequest is what the master sent for one request.
type credRequest struct {
	target string
	header http.Header
	body   *credBuffer
}

// credBuffer is a byte buffer that the recording body and the test read from different goroutines.
type credBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *credBuffer) Write(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
}

func (b *credBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// credTee copies every byte the transport reads from a request body into rec, as it reads it, so a streamed body (an
// upload, the frames of a terminal) is recorded without waiting for it to end.
type credTee struct {
	io.ReadCloser
	rec *credBuffer
}

func (t *credTee) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	if n > 0 {
		t.rec.Write(p[:n])
	}
	return n, err
}

// credRecorder is an HTTP transport that forwards each request and keeps a copy of what the master sent.
type credRecorder struct {
	next http.RoundTripper
	mu   sync.Mutex
	reqs []*credRequest
}

func (r *credRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := &credRequest{target: req.URL.String(), header: req.Header.Clone(), body: &credBuffer{}}
	out := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		out.Body = &credTee{ReadCloser: req.Body, rec: rec.body}
	}
	r.mu.Lock()
	r.reqs = append(r.reqs, rec)
	r.mu.Unlock()
	return r.next.RoundTrip(out)
}

// requests returns a copy of the requests recorded so far.
func (r *credRecorder) requests() []*credRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*credRequest(nil), r.reqs...)
}

// credHeaderNames returns the header names that look like a credential (relayprototest.IsCredentialName).
func credHeaderNames(reqs []*credRequest) []string {
	var found []string
	for _, req := range reqs {
		for name := range req.header {
			if relayprototest.IsCredentialName(name) {
				found = append(found, name)
			}
		}
	}
	return found
}

// credLeaks returns where the canary appears in what the master sent: the target, a header name or value, or the body.
func credLeaks(reqs []*credRequest, canary string) []string {
	var found []string
	for _, req := range reqs {
		if strings.Contains(req.target, canary) {
			found = append(found, "target "+req.target)
		}
		for name, values := range req.header {
			if strings.Contains(name, canary) {
				found = append(found, "header name "+name+" of "+req.target)
			}
			for _, value := range values {
				if strings.Contains(value, canary) {
					found = append(found, "header "+name+" of "+req.target)
				}
			}
		}
		if bytes.Contains(req.body.Bytes(), []byte(canary)) {
			found = append(found, "body of "+req.target)
		}
	}
	return found
}

// credSentTo reports whether the master sent a request to the path.
func credSentTo(reqs []*credRequest, path string) bool {
	for _, req := range reqs {
		if strings.HasSuffix(req.target, path) {
			return true
		}
	}
	return false
}

// credBodyOf returns the recorded body of the first request to the path. The request must have been sent.
func credBodyOf(t *testing.T, reqs []*credRequest, path string) *credBuffer {
	t.Helper()
	for _, req := range reqs {
		if strings.HasSuffix(req.target, path) {
			return req.body
		}
	}
	require.Failf(t, "no request was recorded for the path", "%s", path)
	return nil
}

// credBundleRef returns the ref that the bundle at bundlePath carries for the commit tip.
func credBundleRef(t *testing.T, bundlePath string, tip string) string {
	t.Helper()
	for _, line := range strings.Split(gitCmd(t, filepath.Dir(bundlePath), "bundle", "list-heads", bundlePath), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == tip {
			return fields[1]
		}
	}
	require.Failf(t, "the bundle carries no ref for the base", "tip %s", tip)
	return ""
}

// credCanary returns a secret-looking value that is unique to the test run.
func credCanary(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 16)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return "canary-" + hex.EncodeToString(raw)
}

// TestMasterRequestsToANodeCarryNoCredentials runs the master's transfer, worktree, terminal and event requests against
// a node, with the canary in the master's environment and in the git configuration of its repository, and asserts that no
// request carries the canary or a credential-like header.
func TestMasterRequestsToANodeCarryNoCredentials(t *testing.T) {
	isolateGit(t)
	canary := credCanary(t)
	t.Setenv("IWF_RELAY_CANARY", canary)

	master, _ := newMaster(t)
	endpoint, nodeRoot, hub := startRelayNodeWithHub(t, master, true)
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)
	// The credentials a user has on the master: an authorization header and a remote URL with a password. The canary is
	// not committed, so it is absent from the bundle's objects.
	gitCmd(t, repo, "config", "http.extraHeader", "Authorization: Bearer "+canary)
	gitCmd(t, repo, "remote", "add", "origin", "https://ci:"+canary+"@git.example.test/team/project.git")
	require.Equal(t, canary, os.Getenv("IWF_RELAY_CANARY"), "the canary is in the master's environment")
	require.Contains(t, gitCmd(t, repo, "config", "--get", "http.extraHeader"), canary, "the canary is in the master's git configuration")

	client := relayproto.NewClient(master, endpoint.Fingerprint)
	recorder := &credRecorder{next: client.Transport}
	client.Transport = recorder
	base := "https://" + endpoint.Address
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// The bundle of the base, sent the way the start flow sends it.
	adapter, err := git.NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	bundle, err := adapter.BundleBase(ctx, repo, "main", nil, t.TempDir())
	require.NoError(t, err)
	file, err := os.Open(bundle.Path)
	require.NoError(t, err)
	defer file.Close() //nolint:errcheck // read-only file
	info, err := file.Stat()
	require.NoError(t, err)
	// The bundle carries the base under a pinned ref, which the node stores the base under: read it from the bundle.
	ref := credBundleRef(t, bundle.Path, bundle.Tip)
	_, err = relayproto.UploadBundle(ctx, client, base, relayproto.BundleHeader{Repo: repoKey, Ref: ref, Size: info.Size()}, file)
	require.NoError(t, err)

	// The worktree of the task, created from the transferred base.
	_, err = relayproto.CreateWorktree(ctx, client, base, relayproto.CreateWorktreeRequest{
		Repo: repoKey, BaseRef: ref, Branch: "iwf/task-1", Path: "ws/task-1",
	})
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(nodeRoot, "ws", "task-1", ".git"))

	// A terminal in that worktree, driven the way a task drives it: input, then a window resize. The frames are written after
	// the open request, so the scan must see them too. Each wait is for the bytes to appear in the recorded request, because
	// the transport reads the pipe before the recorder does.
	term, err := relayproto.OpenTerminal(ctx, client, base, relayproto.TerminalOpen{
		Path: "ws/task-1", Name: "sh", Args: []string{"-c", "sleep 5"}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way
	terminal := credBodyOf(t, recorder.requests(), relayproto.TerminalPath)
	_, err = term.Write([]byte("echo ready\n"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return bytes.Contains(terminal.Bytes(), []byte("echo ready")) },
		10*time.Second, 10*time.Millisecond, "the input frame was recorded")
	require.NoError(t, term.Resize(30, 100))
	require.Eventually(t, func() bool { return bytes.Contains(terminal.Bytes(), []byte(`"rows":30`)) },
		10*time.Second, 10*time.Millisecond, "the resize frame was recorded")

	// The event stream of the node. The master sends nothing on it after the open request (an empty body), so reading one
	// event from the node only proves the stream is live.
	stream, err := relayproto.OpenEvents(ctx, client, base, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way
	hub.Publish(relayproto.Event{Kind: "hook", Task: "task-1", Payload: json.RawMessage(`{"ok":true}`)})
	event, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "hook", event.Kind, "the node streamed the event it published")

	reqs := recorder.requests()
	for _, path := range []string{relayproto.GitBundlePath, relayproto.GitWorktreeCreatePath, relayproto.TerminalPath, relayproto.EventsPath} {
		require.True(t, credSentTo(reqs, path), "the round trip reached %s", path)
	}
	assert.Empty(t, credLeaks(reqs, canary), "the master sent the canary to the node")
	assert.Empty(t, credHeaderNames(reqs), "the master sent a credential-like header")
}

// TestCredentialScanFlagsASecretOnTheWire is the control of the scan above: a request that does carry the canary, in its
// header or its body, is reported, so an empty result above means the scan looked.
func TestCredentialScanFlagsASecretOnTheWire(t *testing.T) {
	canary := credCanary(t)
	header := http.Header{"Authorization": {"Bearer " + canary}}
	body := &credBuffer{}
	body.Write([]byte("payload " + canary))
	reqs := []*credRequest{
		{target: "https://node/relay/v1/hello", header: header, body: &credBuffer{}},
		{target: "https://node/relay/v1/git/bundle", header: http.Header{}, body: body},
	}

	leaks := credLeaks(reqs, canary)
	assert.Len(t, leaks, 2, "the canary in the first request's header value and in the second request's body are both reported")
	assert.Contains(t, credHeaderNames(reqs), "Authorization")
}
