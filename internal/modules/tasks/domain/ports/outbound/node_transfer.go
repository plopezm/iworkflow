package outbound

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrNodeBaseNotTransferred means a task was created on an irelay node before its base was sent to that node.
var ErrNodeBaseNotTransferred = errors.New("la base no se ha enviado al nodo todavía")

// NodeTransfer sends the committed history of a base to an irelay node, so the node can create the task worktree from
// it. It is separate from Worktree on purpose: only the start flow sends code, and only after the bundle is built.
type NodeTransfer interface {
	// TransferBase sends the bundle at bundlePath, whose commit is tip, to the node nodeID under the repository key
	// repoKey (see NodeRepoKey). It returns the ref the node stored the base under: the caller passes it to Create with
	// WithNodeBase. It never sends credentials; the node never contacts the origin.
	TransferBase(ctx context.Context, nodeID string, repoKey string, bundlePath string, tip string) (string, error)
}

// nodeBaseKey is the context key of the base a node worktree is created from.
type nodeBaseKey struct{}

// WithNodeBase returns ctx carrying the ref the node stored the base under (what TransferBase returns). Create on a node
// needs it, because the worktree branches from the transferred base and Create only names the local base.
func WithNodeBase(ctx context.Context, ref string) context.Context {
	return context.WithValue(ctx, nodeBaseKey{}, ref)
}

// NodeBaseOf returns the transferred base ref carried by ctx, or the empty string when none was transferred.
func NodeBaseOf(ctx context.Context) string {
	ref, _ := ctx.Value(nodeBaseKey{}).(string)
	return ref
}

// maxRepoKeyName bounds the readable part of a repository key.
const maxRepoKeyName int = 32

// repoKeyDigestBytes is how many bytes of the path digest a repository key keeps; it tells apart two folders that share a name.
const repoKeyDigestBytes int = 6

// NodeRepoKey names the repository of this PC on an irelay node. It is stable for one folder, distinct for folders that
// share a name, and always a valid node repo key: a letter, then letters, digits, dashes and underscores only.
func NodeRepoKey(repoPath string) string {
	clean := filepath.Clean(repoPath)
	sum := sha256.Sum256([]byte(clean))
	var name strings.Builder
	for _, r := range filepath.Base(clean) {
		if name.Len() >= maxRepoKeyName {
			break
		}
		if isRepoKeyRune(r) {
			name.WriteRune(r)
			continue
		}
		name.WriteRune('-')
	}
	return "r-" + name.String() + "-" + hex.EncodeToString(sum[:repoKeyDigestBytes])
}

// isRepoKeyRune reports whether r may appear as is in a repository key: an ASCII letter or digit, or an underscore.
func isRepoKeyRune(r rune) bool {
	return (r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r))) || r == '_'
}
