package relayproto

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const (
	// ProtocolVersion is bumped on every incompatible change of the master-node protocol; peers with another
	// version are refused at the handshake instead of failing later in odd ways.
	//
	// Version 2 added FrameHeartbeat to the event stream and the master's idle timeout that depends on it: a version 1
	// node sends no heartbeats, so a version 2 master would drop its event stream every 45 seconds. Each side refuses
	// the other with 426 and names both versions, so the pair fails at the handshake with a clear message.
	//
	// Version 3 added the hook field of the terminal open: a version 2 node ignores it and would start an agent without
	// its hooks, so the master would never see the agent's events. The handshake refuses that pair instead.
	ProtocolVersion int = 3

	// HelloPath is the first request of a master to a node. Later channels live under BasePath.
	BasePath  string = "/relay/v1"
	HelloPath string = BasePath + "/hello"

	versionHeader string = "Relay-Protocol-Version"
	maxHelloBytes int64  = 4096
)

// Hello is what a node answers to the handshake.
type Hello struct {
	Version     int    `json:"version"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

// VersionMismatchError reports peers that speak different protocol versions.
type VersionMismatchError struct {
	Local  int
	Remote int
}

func (e *VersionMismatchError) Error() string {
	if e.Remote == 0 {
		return fmt.Sprintf("relay protocol version mismatch: this side speaks %d, the node speaks another one; update the older one", e.Local)
	}
	return fmt.Sprintf("relay protocol version mismatch: this side speaks %d, the node speaks %d; update the older one", e.Local, e.Remote)
}

// HelloHandler answers the handshake of a node, or 426 with its own version when the master speaks another one.
func HelloHandler(node Identity) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hello := Hello{Version: ProtocolVersion, Name: node.Name, Fingerprint: node.Fingerprint}
		if !versionAccepted(r) {
			writeHello(w, http.StatusUpgradeRequired, hello)
			return
		}
		writeHello(w, http.StatusOK, hello)
	})
}

// RequireVersion serves next only to a peer that announces this protocol version. Any other peer gets 426 with this
// side's version, the answer the handshake gives, so every route fails the same way on a mismatch.
func RequireVersion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !versionAccepted(r) {
			writeHello(w, http.StatusUpgradeRequired, Hello{Version: ProtocolVersion})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func versionAccepted(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get(versionHeader)) == strconv.Itoa(ProtocolVersion)
}

func writeHello(w http.ResponseWriter, status int, hello Hello) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(hello) //nolint:errcheck // nothing useful to do when the peer is gone
}

// answerError is the error of a non-2xx answer of a stream route: a 426 is a version mismatch that names both versions,
// any other status is a RemoteError.
func answerError(resp *http.Response) error {
	if resp.StatusCode != http.StatusUpgradeRequired {
		return remoteError(resp)
	}
	var hello Hello
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxHelloBytes)).Decode(&hello); err != nil {
		hello = Hello{}
	}
	return &VersionMismatchError{Local: ProtocolVersion, Remote: hello.Version}
}

// Handshake performs the handshake with the current protocol version.
func Handshake(ctx context.Context, client *http.Client, baseURL string) (Hello, error) {
	return HandshakeVersion(ctx, client, baseURL, ProtocolVersion)
}

// HandshakeVersion is Handshake announcing an explicit version; tests use it to simulate an outdated peer.
func HandshakeVersion(ctx context.Context, client *http.Client, baseURL string, version int) (Hello, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+HelloPath, nil)
	if err != nil {
		return Hello{}, fmt.Errorf("build the handshake request: %w", err)
	}
	req.Header.Set(versionHeader, strconv.Itoa(version))
	resp, err := client.Do(req)
	if err != nil {
		return Hello{}, fmt.Errorf("relay handshake: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if resp.ProtoMajor != 2 {
		return Hello{}, ErrNotHTTP2
	}
	// The body is only trusted after the status: a peer of another version, a proxy or a different server may answer
	// with something that is not a Hello, and the diagnosis must not be lost to a decoding error.
	var hello Hello
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, maxHelloBytes)).Decode(&hello)
	switch {
	case resp.StatusCode == http.StatusUpgradeRequired:
		if decodeErr != nil {
			hello = Hello{}
		}
		return Hello{}, &VersionMismatchError{Local: version, Remote: hello.Version}
	case resp.StatusCode != http.StatusOK:
		return Hello{}, fmt.Errorf("relay handshake: unexpected status %d", resp.StatusCode)
	case decodeErr != nil:
		return Hello{}, fmt.Errorf("decode the handshake answer: %w", decodeErr)
	}
	return hello, nil
}
