package relayproto

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
)

const (
	// GitBasePath groups the code transfer routes. Each route requires the protocol version the handshake requires and
	// is served behind the same mutual TLS.
	GitBasePath           string = BasePath + "/git"
	GitBundlePath         string = GitBasePath + "/bundle"
	GitWorktreeCreatePath string = GitBasePath + "/worktree/create"
	GitWorktreeExistsPath string = GitBasePath + "/worktree/exists"
	GitWorktreeRemovePath string = GitBasePath + "/worktree/remove"

	// MaxBundleFrameBytes bounds the JSON header that starts a bundle upload. The bundle after it is not bounded here:
	// it is streamed to the node, never buffered whole.
	MaxBundleFrameBytes uint32 = 64 << 10

	// maxAnswerBytes bounds every JSON answer a master reads from a node.
	maxAnswerBytes int64 = 64 << 10

	frameLengthBytes int = 4
)

// ErrBadFrame reports a bundle upload whose header frame is empty, oversized or not JSON.
var ErrBadFrame error = errors.New("invalid bundle frame")

// ErrorCode names why a node refused a git request. The text in ErrorResponse is for people; the code is for the master.
type ErrorCode string

const (
	CodeInvalidRequest        ErrorCode = "invalid_request"
	CodeInvalidPath           ErrorCode = "invalid_path"
	CodeOutsideRoots          ErrorCode = "outside_roots"
	CodeNotTaskBranch         ErrorCode = "not_task_branch"
	CodeBundleInvalid         ErrorCode = "bundle_invalid"
	CodeMissingPrerequisites  ErrorCode = "missing_prerequisites"
	CodeBaseNotTransferred    ErrorCode = "base_not_transferred"
	CodeWorktreeExists        ErrorCode = "worktree_exists"
	CodeBranchExists          ErrorCode = "branch_exists"
	CodeWorktreeRemoveRefused ErrorCode = "worktree_remove_refused"
	CodeBundleTooLarge        ErrorCode = "bundle_too_large"
	CodeBundleSizeMismatch    ErrorCode = "bundle_size_mismatch"
	CodeInsufficientSpace     ErrorCode = "insufficient_space"
	CodeTooManyEntries        ErrorCode = "too_many_entries"
	CodeGitTimeout            ErrorCode = "git_timeout"
	CodeInternal              ErrorCode = "internal"
)

// BundleHeader starts a bundle upload. Repo is the repo key the cache repository is named after; Ref is the full ref
// inside the bundle that the node stores, such as refs/heads/main or refs/remotes/origin/main. Size is the byte count of
// the bundle that follows the frame, or 0 when the master does not declare it. It is additive: a master that does not
// send it produces the frame it always produced, and a node that does not read it ignores it.
type BundleHeader struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	Size int64  `json:"size,omitempty"`
}

// BundleResult is the answer to a stored bundle: the ref the node now holds and the commit it points to.
type BundleResult struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	Sha  string `json:"sha"`
}

// CreateWorktreeRequest creates a task worktree and its branch from a transferred ref. Path is workspace-relative with
// forward slashes; BaseRef is the ref the bundle carried, not the node's internal name for it.
type CreateWorktreeRequest struct {
	Repo    string `json:"repo"`
	BaseRef string `json:"baseRef"`
	Branch  string `json:"branch"`
	Path    string `json:"path"`
}

// CreateWorktreeResult reports the worktree that was created and the commit it checked out.
type CreateWorktreeResult struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
}

// WorktreeExistsRequest asks whether a workspace-relative folder is a worktree of the node cache. Repo names the cache
// repository to check; empty, the node answers from the folder alone (a master that restarted knows no repository).
type WorktreeExistsRequest struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// WorktreeExistsResult is the answer to WorktreeExistsRequest.
type WorktreeExistsResult struct {
	Exists bool `json:"exists"`
}

// RemoveWorktreeRequest removes a task worktree and its branch. The node refuses any branch that is not a task branch.
// A worktree or branch that is already gone is not an error, so the request can be retried.
//
// ConfirmedHead, when set, is the commit the master confirmed as its copy of the branch: the node removes the branch only
// while it is still at that commit, so a branch that moved since the copy keeps its worktree. Empty means no confirmation.
type RemoveWorktreeRequest struct {
	Repo          string `json:"repo"`
	Path          string `json:"path"`
	Branch        string `json:"branch"`
	ConfirmedHead string `json:"confirmed_head,omitempty"`
}

// ErrorResponse is the JSON body of every refused git request.
type ErrorResponse struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// RemoteError is a git request the node refused or failed, as the master sees it.
type RemoteError struct {
	Status  int
	Code    ErrorCode
	Message string
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("relay node refused the request (%d, %s): %s", e.Status, e.Code, e.Message)
}

// WriteError answers a git request with a refusal of the given status and code.
func WriteError(w http.ResponseWriter, status int, code ErrorCode, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Code: code, Message: message}) //nolint:errcheck // nothing useful to do when the peer is gone
}

// EncodeBundleFrame returns the bytes that start a bundle upload: a 4-byte big-endian length and the JSON header.
// The bundle bytes follow it in the same body.
func EncodeBundleFrame(header BundleHeader) ([]byte, error) {
	if header.Size < 0 {
		return nil, fmt.Errorf("%w: bundle of %d bytes", ErrBadFrame, header.Size)
	}
	payload, err := json.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encode the bundle header: %w", err)
	}
	if len(payload) == 0 || uint64(len(payload)) > uint64(MaxBundleFrameBytes) {
		return nil, fmt.Errorf("%w: header of %d bytes", ErrBadFrame, len(payload))
	}
	frame := make([]byte, frameLengthBytes+len(payload))
	binary.BigEndian.PutUint32(frame, uint32(len(payload))) // bounded by MaxBundleFrameBytes above
	copy(frame[frameLengthBytes:], payload)
	return frame, nil
}

// ReadBundleFrame reads the header frame of a bundle upload and leaves r positioned at the first bundle byte.
// It reads exactly the frame, so the rest of the body can be streamed to disk.
func ReadBundleFrame(r io.Reader) (BundleHeader, error) {
	var lengthBytes [frameLengthBytes]byte
	if _, err := io.ReadFull(r, lengthBytes[:]); err != nil {
		return BundleHeader{}, fmt.Errorf("read the bundle header length: %w", err)
	}
	length := binary.BigEndian.Uint32(lengthBytes[:])
	if length == 0 || length > MaxBundleFrameBytes {
		return BundleHeader{}, fmt.Errorf("%w: header of %d bytes", ErrBadFrame, length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return BundleHeader{}, fmt.Errorf("read the bundle header: %w", err)
	}
	var header BundleHeader
	if err := json.Unmarshal(payload, &header); err != nil {
		return BundleHeader{}, fmt.Errorf("%w: %w", ErrBadFrame, err)
	}
	if header.Size < 0 {
		return BundleHeader{}, fmt.Errorf("%w: bundle of %d bytes", ErrBadFrame, header.Size)
	}
	return header, nil
}

// UploadBundle streams a bundle to the node after its header frame and returns the tip the node stored. The bundle
// is read as it is sent; it is never held in memory whole. When the size of the bundle is known (an in-memory reader or
// a file on disk) the frame declares it and the request carries its Content-Length. When it is not known the bundle
// streams with an unknown length, and the node relies on its streamed cap and its disk-full check.
func UploadBundle(ctx context.Context, client *http.Client, baseURL string, header BundleHeader, bundle io.Reader) (BundleResult, error) {
	size, err := bundleSize(header.Size, bundle)
	if err != nil {
		return BundleResult{}, err
	}
	header.Size = size
	frame, err := EncodeBundleFrame(header)
	if err != nil {
		return BundleResult{}, err
	}
	body := io.MultiReader(bytes.NewReader(frame), bundle)
	if size > 0 {
		// Limited to the declared size, so the body is exactly the length the request declares.
		body = io.MultiReader(bytes.NewReader(frame), io.LimitReader(bundle, size))
	}
	req, err := newRequest(ctx, baseURL, GitBundlePath, body)
	if err != nil {
		return BundleResult{}, err
	}
	if size > 0 {
		req.ContentLength = int64(len(frame)) + size
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	var result BundleResult
	if err := do(client, req, &result); err != nil {
		return BundleResult{}, err
	}
	return result, nil
}

// bundleSize returns the size an upload declares. A reader that reports its length (an in-memory reader or a regular file
// on disk) is authoritative: a declared size that disagrees with it is refused before anything is sent. A reader that
// reports nothing keeps the declared size, which is 0 when the caller declares none.
//
// The length of a reader is what it still holds from its current position: a file the caller has read from is sized by
// the bytes after its offset, so the frame and Content-Length describe the bytes that are sent.
func bundleSize(declared int64, bundle io.Reader) (int64, error) {
	if declared < 0 {
		return 0, fmt.Errorf("%w: bundle of %d bytes", ErrBadFrame, declared)
	}
	known := int64(-1)
	switch b := bundle.(type) {
	case interface{ Len() int }:
		known = int64(b.Len())
	case interface{ Stat() (fs.FileInfo, error) }:
		info, err := b.Stat()
		if err != nil {
			return 0, fmt.Errorf("size the bundle: %w", err)
		}
		if info.Mode().IsRegular() {
			known = remainingBytes(bundle, info.Size())
		}
	}
	if known < 0 {
		return declared, nil
	}
	if declared != 0 && declared != known {
		return 0, fmt.Errorf("the declared bundle size %d does not match the %d bytes to send", declared, known)
	}
	return known, nil
}

// remainingBytes returns the bytes a regular file of size holds from its current offset. A reader that cannot report its
// offset, or an offset past the end, has no known length: -1 makes the upload stream with an unknown length.
func remainingBytes(bundle io.Reader, size int64) int64 {
	seeker, ok := bundle.(io.Seeker)
	if !ok {
		return -1
	}
	offset, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil || offset < 0 || offset > size {
		return -1
	}
	return size - offset
}

// CreateWorktree asks the node to create a task worktree and branch from a transferred ref.
func CreateWorktree(ctx context.Context, client *http.Client, baseURL string, in CreateWorktreeRequest) (CreateWorktreeResult, error) {
	var out CreateWorktreeResult
	if err := postJSON(ctx, client, baseURL, GitWorktreeCreatePath, in, &out); err != nil {
		return CreateWorktreeResult{}, err
	}
	return out, nil
}

// WorktreeExists reports whether the node has a worktree of the repo key at the workspace-relative path.
func WorktreeExists(ctx context.Context, client *http.Client, baseURL string, repo string, path string) (bool, error) {
	var out WorktreeExistsResult
	if err := postJSON(ctx, client, baseURL, GitWorktreeExistsPath, WorktreeExistsRequest{Repo: repo, Path: path}, &out); err != nil {
		return false, err
	}
	return out.Exists, nil
}

// RemoveWorktree asks the node to remove a task worktree and its branch.
func RemoveWorktree(ctx context.Context, client *http.Client, baseURL string, in RemoveWorktreeRequest) error {
	return postJSON(ctx, client, baseURL, GitWorktreeRemovePath, in, nil)
}

func postJSON(ctx context.Context, client *http.Client, baseURL string, path string, in any, out any) error {
	return postJSONLimit(ctx, client, baseURL, path, in, out, maxAnswerBytes)
}

// postJSONLimit is postJSON for an answer that may be larger than maxAnswerBytes; limit bounds the answer read.
func postJSONLimit(ctx context.Context, client *http.Client, baseURL string, path string, in any, out any, limit int64) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode the request for %s: %w", path, err)
	}
	req, err := newRequest(ctx, baseURL, path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return doLimit(client, req, out, limit)
}

func newRequest(ctx context.Context, baseURL string, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, body)
	if err != nil {
		return nil, fmt.Errorf("build the request for %s: %w", path, err)
	}
	return req, nil
}

// do sends a git request with this side's protocol version. A 426 is a version mismatch, any other non-2xx status is
// a RemoteError, and a 2xx answer is decoded into out when out is not nil.
func do(client *http.Client, req *http.Request, out any) error {
	return doLimit(client, req, out, maxAnswerBytes)
}

// doLimit is do with a bound on the answer it decodes.
func doLimit(client *http.Client, req *http.Request, out any, limit int64) error {
	req.Header.Set(versionHeader, strconv.Itoa(ProtocolVersion))
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("relay request %s: %w", req.URL.Path, err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if resp.ProtoMajor != 2 {
		return ErrNotHTTP2
	}
	switch {
	case resp.StatusCode < http.StatusOK || resp.StatusCode > 299:
		return statusError(resp)
	case out == nil || resp.StatusCode == http.StatusNoContent:
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(out); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", req.URL.Path, err)
	}
	return nil
}

// statusError is the error of a refused request: a 426 is a version mismatch, any other status a RemoteError.
func statusError(resp *http.Response) error {
	if resp.StatusCode == http.StatusUpgradeRequired {
		var hello Hello
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxHelloBytes)).Decode(&hello); err != nil {
			hello = Hello{}
		}
		return &VersionMismatchError{Local: ProtocolVersion, Remote: hello.Version}
	}
	return remoteError(resp)
}

func remoteError(resp *http.Response) error {
	var body ErrorResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(&body); err != nil || body.Code == "" {
		return &RemoteError{Status: resp.StatusCode, Code: CodeInternal, Message: http.StatusText(resp.StatusCode)}
	}
	return &RemoteError{Status: resp.StatusCode, Code: body.Code, Message: body.Message}
}
