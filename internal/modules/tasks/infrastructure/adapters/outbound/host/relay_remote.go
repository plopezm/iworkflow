// relay_remote.go is the master side of an irelay node of the host package: it dials the node over the pinned mutual TLS
// channel and sends the git requests of the node protocol.
//
//nolint:wrapcheck // Errors are wrapped with the operation that failed; the node's refusals keep their text.
package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// lookupTimeout bounds the registry read that finds the address of a node.
	lookupTimeout time.Duration = 5 * time.Second
	// controlTimeout bounds one control request (create, exists, remove). A bundle upload is bounded by its context only:
	// its size is not known in advance.
	controlTimeout time.Duration = 3 * time.Minute
	// transferTimeout bounds one base upload, whatever the caller context allows: a stalled node must not hold a start forever.
	transferTimeout time.Duration = 30 * time.Minute
	// listHeadsTimeout bounds the read of the bundle header that names the ref to send.
	listHeadsTimeout time.Duration = 30 * time.Second
	// idleConnTimeout closes the connections a node is no longer using, so a removed node does not keep sockets open.
	idleConnTimeout time.Duration = 90 * time.Second
)

// RelayRemote is the remote worktree host of the irelay nodes. ForNode returns the worktree host of one node: its git
// operations are node calls. It also sends the bases of the tasks to the nodes (outbound.NodeTransfer).
//
// It holds one HTTP/2 client per node, so the connection is reused across calls, and the master identity presented to
// every node. It never sends credentials: the node receives committed code only, and paths as workspace-relative,
// forward-slash strings (S12). Every node is looked up at the time of the call, so a node that is disabled or
// forgotten stops being used at once.
//
// What each Worktree method does on a node. Tn is the task of odd/tasks/relay.md that serves the operation, and Sn the
// spec it comes from:
//
//	| Method                                                  | Node behavior                                                        |
//	| WorktreePath                                            | this PC's path convention (worktrees folder); no node call           |
//	| Create                                                  | CreateWorktree from the base sent with TransferBase (WithNodeBase)   |
//	| Exists                                                  | WorktreeExists by path alone (no repository: it survives a restart)  |
//	| Remove                                                  | RemoveWorktree (worktree and task branch)                            |
//	| BranchExists                                            | ErrNodeNotReady: the node has no branch route; the base check of     |
//	|                                                         | the start runs on the master repository (T5d)                        |
//	| ListBranches, RefreshRemotes                            | ErrNodeNotReady: the remote view is the master's (T5c, T6)           |
//	| CommitAll                                               | ErrNodeNotReady: the WIP commit on the node is T7                    |
//	| DiffLive, DiffCommitted                                 | LiveDiff: the node diffs against the base it recorded at Create (T6) |
//	| Diff, DiffFingerprint, PinRange, DiffRange, Merge       | ErrNodeNotReady: needs the node commits on the master (T7)           |
//	| DirtyTree                                               | ErrNodeNotReady: the dirty check reads the master repository (T5e)   |
//	| RemoveContainer                                         | ErrNodeNotReady: the container folder is the master's (T6, T7)       |
//	| SweepOrphans, WaitForCleanup                            | not routed here: the router keeps them on this PC                    |
//
// A node that is unknown, disabled or unreachable, or that presents another certificate or protocol version, is
// werrors.ErrNodeNotReady with the cause in the chain. A refusal the node answers (a conflict, a path it does not
// allow) is returned as the node's *relayproto.RemoteError, not as "not ready".
type RelayRemote struct {
	endpoints     outbound.NodeEndpoints
	master        relayproto.Identity
	worktreesRoot string

	mu      sync.Mutex
	clients map[string]nodeClient
}

// nodeClient is the HTTP/2 client of one node, with the endpoint it was built for: a node whose address or pinned
// fingerprint changed gets a new client.
type nodeClient struct {
	address     string
	fingerprint string
	client      *http.Client
}

var (
	_ outbound.RemoteWorktrees = (*RelayRemote)(nil)
	_ outbound.NodeTransfer    = (*RelayRemote)(nil)
	_ outbound.Worktree        = (*relayWorktree)(nil)
)

// NewRelayRemote builds the remote host over the registry of the nodes. master is the identity the master presents to
// every node, and worktreesRoot is the folder the master creates task worktrees in: a worktree path is sent to a node as
// its path relative to that folder.
func NewRelayRemote(endpoints outbound.NodeEndpoints, master relayproto.Identity, worktreesRoot string) *RelayRemote {
	return &RelayRemote{
		endpoints:     endpoints,
		master:        master,
		worktreesRoot: worktreesRoot,
		clients:       map[string]nodeClient{},
	}
}

// relayWorktree is the worktree host of one node, for the endpoint and client resolved when it was requested.
type relayWorktree struct {
	remote   *RelayRemote
	endpoint outbound.NodeEndpoint
	client   *http.Client
}

// ForNode returns the worktree host of the node nodeID. An unknown, disabled or unreadable node is not ready.
func (r *RelayRemote) ForNode(nodeID string) (outbound.Worktree, error) {
	endpoint, client, err := r.resolve(context.Background(), nodeID)
	if err != nil {
		return nil, err
	}
	return &relayWorktree{remote: r, endpoint: endpoint, client: client}, nil
}

// TransferBase sends the bundle at bundlePath to the node nodeID under repoKey. The ref the bundle carries is read from
// the bundle itself, the one whose commit is tip; the node must answer with that same commit. It returns the ref the node
// stored, which Create needs (outbound.WithNodeBase).
func (r *RelayRemote) TransferBase(ctx context.Context, nodeID string, repoKey string, bundlePath string, tip string) (string, error) {
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return "", err
	}
	ref, err := bundleRef(ctx, bundlePath, tip)
	if err != nil {
		return "", err
	}
	file, err := os.Open(bundlePath)
	if err != nil {
		return "", fmt.Errorf("abrir el paquete de la base: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	uploadCtx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	slog.InfoContext(ctx, "sending the base to a node", "node", nodeID, "bundle", bundlePath, "repo", repoKey)
	result, err := relayproto.UploadBundle(uploadCtx, client, baseURL(endpoint), relayproto.BundleHeader{Repo: repoKey, Ref: ref}, file)
	if err != nil {
		return "", nodeCallError("enviar la base", err)
	}
	if result.Sha != tip {
		return "", fmt.Errorf("el nodo guardó el commit %s y no el base %s", result.Sha, tip)
	}
	return result.Ref, nil
}

// Events opens the event stream of the node nodeID: the hooks and notifications of the agents that run there (S11). The
// caller reads it until it ends and opens it again when it fails. A node that cannot be reached is not ready.
func (r *RelayRemote) Events(ctx context.Context, nodeID string) (*relayproto.EventStream, error) {
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	stream, err := relayproto.OpenEvents(ctx, client, baseURL(endpoint), relayproto.EventIdleTimeout)
	if err != nil {
		return nil, nodeCallError("abrir los eventos", err)
	}
	return stream, nil
}

// resolve looks the node up and returns its endpoint with the client that dials it. Every refusal is not ready.
func (r *RelayRemote) resolve(ctx context.Context, nodeID string) (outbound.NodeEndpoint, *http.Client, error) {
	if nodeID == "" {
		return outbound.NodeEndpoint{}, nil, notReady("la tarea no tiene nodo")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	endpoint, found, err := r.endpoints.Lookup(lookupCtx, nodeID)
	if err != nil {
		return outbound.NodeEndpoint{}, nil, fmt.Errorf("%w: leer el nodo %s: %w", werrors.ErrNodeNotReady, nodeID, err)
	}
	if !found {
		return outbound.NodeEndpoint{}, nil, notReady(fmt.Sprintf("el nodo %s no existe", nodeID))
	}
	if !endpoint.Enabled {
		return outbound.NodeEndpoint{}, nil, notReady(fmt.Sprintf("el nodo %s está desactivado", endpoint.Name))
	}
	return endpoint, r.clientFor(endpoint), nil
}

// clientFor returns the client of the node, reusing the one that is still pinned to the same address and fingerprint.
func (r *RelayRemote) clientFor(endpoint outbound.NodeEndpoint) *http.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, ok := r.clients[endpoint.ID]; ok {
		if current.address == endpoint.Address && current.fingerprint == endpoint.Fingerprint {
			return current.client
		}
		if transport, ok := current.client.Transport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
	}
	client := relayproto.NewClient(r.master, endpoint.Fingerprint)
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.IdleConnTimeout = idleConnTimeout
	}
	r.clients[endpoint.ID] = nodeClient{address: endpoint.Address, fingerprint: endpoint.Fingerprint, client: client}
	return client
}

// wirePath returns the path of a worktree relative to the worktrees folder, with forward slashes, as the node expects.
// A path outside that folder is a caller error and never reaches the wire.
func (r *RelayRemote) wirePath(path string) (string, error) {
	rel, err := filepath.Rel(r.worktreesRoot, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("el worktree %s está fuera de la carpeta de worktrees", path)
	}
	return filepath.ToSlash(rel), nil
}

// bundleRef reads the bundle header and returns the ref whose commit is tip: the name the node stores the base under.
// A bundle that lists no head with that commit is refused.
func bundleRef(ctx context.Context, bundlePath string, tip string) (string, error) {
	listCtx, cancel := context.WithTimeout(ctx, listHeadsTimeout)
	defer cancel()
	cmd := exec.CommandContext(listCtx, "git", "bundle", "list-heads", bundlePath)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("leer el paquete de la base: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == tip {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("el paquete de la base no contiene el commit %s", tip)
}

// baseURL is the address of the node over HTTPS, which the node serves with mutual TLS.
func baseURL(endpoint outbound.NodeEndpoint) string {
	return "https://" + endpoint.Address
}

// notReady is the typed refusal of a node that cannot run the operation now; detail says why, for the user.
func notReady(detail string) error {
	return fmt.Errorf("%w: %s", werrors.ErrNodeNotReady, detail)
}

// unsupported is the refusal of an operation that no node call serves yet (see the table on RelayRemote).
func unsupported(operation string) error {
	return notReady(operation + " todavía no está disponible en un nodo irelay")
}

// nodeCallError turns a failed node call into the error the callers see. A node that answered with a refusal keeps its
// own error; a node that could not be reached, or presented another identity or version, is not ready, with the cause.
func nodeCallError(operation string, err error) error {
	var refused *relayproto.RemoteError
	if errors.As(err, &refused) {
		return fmt.Errorf("el nodo no pudo %s: %w", operation, err)
	}
	return fmt.Errorf("%w: el nodo no respondió a %s: %w", werrors.ErrNodeNotReady, operation, err)
}

// WorktreePath computes the folder of a task worktree on this PC's worktrees folder, the path the master stores.
func (w *relayWorktree) WorktreePath(workspaceName string, dirName string) string {
	return filepath.Join(w.remote.worktreesRoot, workspaceName, dirName)
}

// Create creates the task branch on the node from the base sent with TransferBase, which the context carries. The
// base name is not sent: the node branches from the transferred commit, so the caller must transfer the base first.
func (w *relayWorktree) Create(ctx context.Context, repo string, _ string, branch string, path string) error {
	base := outbound.NodeBaseOf(ctx)
	if base == "" {
		return outbound.ErrNodeBaseNotTransferred
	}
	rel, err := w.remote.wirePath(path)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	if _, err := relayproto.CreateWorktree(callCtx, w.client, baseURL(w.endpoint), relayproto.CreateWorktreeRequest{
		Repo: outbound.NodeRepoKey(repo), BaseRef: base, Branch: branch, Path: rel,
	}); err != nil {
		return nodeCallError("crear el worktree", err)
	}
	return nil
}

// Exists asks the node whether the worktree folder is there. The node answers from the folder alone, so the answer
// survives a restart of this master.
func (w *relayWorktree) Exists(ctx context.Context, path string) (bool, error) {
	rel, err := w.remote.wirePath(path)
	if err != nil {
		return false, err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	exists, err := relayproto.WorktreeExists(callCtx, w.client, baseURL(w.endpoint), "", rel)
	if err != nil {
		return false, nodeCallError("consultar el worktree", err)
	}
	return exists, nil
}

// Remove asks the node to remove the worktree and its task branch. A worktree or branch already gone is not an error.
func (w *relayWorktree) Remove(ctx context.Context, repo string, path string, branch string) error {
	rel, err := w.remote.wirePath(path)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	if err := relayproto.RemoveWorktree(callCtx, w.client, baseURL(w.endpoint), relayproto.RemoveWorktreeRequest{
		Repo: outbound.NodeRepoKey(repo), Path: rel, Branch: branch,
	}); err != nil {
		return nodeCallError("borrar el worktree", err)
	}
	return nil
}

// ListBranches is not served by a node yet.
func (w *relayWorktree) ListBranches(context.Context, string) ([]models.BranchOption, error) {
	return nil, unsupported("listar las ramas")
}

// RefreshRemotes is not served by a node: the remotes are fetched by the master.
func (w *relayWorktree) RefreshRemotes(context.Context, string) error {
	return unsupported("actualizar los remotos")
}

// BranchExists is not served by a node: the node has no branch route, and the base of a start is checked on the master.
func (w *relayWorktree) BranchExists(context.Context, string, string) (bool, error) {
	return false, unsupported("comprobar la rama")
}

// CommitAll is not served by a node yet.
func (w *relayWorktree) CommitAll(context.Context, string, string) (bool, error) {
	return false, unsupported("guardar los cambios")
}

// Diff is not served by a node yet.
func (w *relayWorktree) Diff(context.Context, string, string, string) (models.TaskDiff, error) {
	return models.TaskDiff{}, unsupported("el diff")
}

// DiffLive is the diff of the task worktree on the node: its commits, its edits and its new files, against the base the
// node recorded when it created the worktree. baseBranch is not sent, because the node's base is the one its objects
// match (the commit the task started from), and the master may not hold the node's commits.
func (w *relayWorktree) DiffLive(ctx context.Context, worktree string, _ string) (models.TaskDiff, error) {
	return w.diff(ctx, worktree, relayproto.DiffLive, "leer el diff en vivo")
}

// DiffCommitted is the diff of the commits of the task worktree on the node, against the same recorded base as DiffLive.
func (w *relayWorktree) DiffCommitted(ctx context.Context, worktree string, _ string) (models.TaskDiff, error) {
	return w.diff(ctx, worktree, relayproto.DiffCommitted, "leer el diff de los commits")
}

// diff asks the node for the diff of one of its worktrees. A refusal of the node keeps its text; a node that cannot be
// reached is not ready.
func (w *relayWorktree) diff(ctx context.Context, worktree string, mode relayproto.DiffMode, operation string) (models.TaskDiff, error) {
	rel, err := w.remote.wirePath(worktree)
	if err != nil {
		return models.TaskDiff{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	result, err := relayproto.WorktreeDiff(callCtx, w.client, baseURL(w.endpoint), relayproto.WorktreeDiffRequest{Path: rel, Mode: mode})
	if err != nil {
		return models.TaskDiff{}, nodeCallError(operation, err)
	}
	return models.TaskDiff{Stat: result.Stat, Patch: result.Patch, Truncated: result.Truncated, Commits: result.Commits}, nil
}

// DiffFingerprint is not served by a node yet.
func (w *relayWorktree) DiffFingerprint(context.Context, string, string, string) (string, error) {
	return "", unsupported("la huella del diff")
}

// PinRange is not served by a node yet.
func (w *relayWorktree) PinRange(context.Context, string, string, string, string) (models.DiffRange, error) {
	return models.DiffRange{}, unsupported("fijar el rango del diff")
}

// DiffRange is not served by a node yet.
func (w *relayWorktree) DiffRange(context.Context, string, models.DiffRange) (models.TaskDiff, error) {
	return models.TaskDiff{}, unsupported("el diff del rango")
}

// Merge is not served by a node yet.
func (w *relayWorktree) Merge(context.Context, string, string, string, string) (models.MergeOutcome, error) {
	return models.MergeOutcome{}, unsupported("integrar la rama")
}

// DirtyTree is not served by a node: the warning reads the master repository.
func (w *relayWorktree) DirtyTree(context.Context, string) (bool, error) {
	return false, unsupported("comprobar los cambios sin guardar")
}

// RemoveContainer is not served by a node: the container folder of a multi-project task lives on the master.
func (w *relayWorktree) RemoveContainer(context.Context, string) error {
	return unsupported("borrar la carpeta del contenedor")
}

// SweepOrphans is never routed to a node: the router keeps the sweep on this PC. Reaching it here is a wiring error.
func (w *relayWorktree) SweepOrphans(context.Context, []string) (int, error) {
	return 0, unsupported("la limpieza de huérfanos")
}

// WaitForCleanup is never routed to a node: the router keeps the background deletions on this PC.
func (w *relayWorktree) WaitForCleanup(context.Context) {}
