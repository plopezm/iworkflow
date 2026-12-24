// Package remote holds the terminal adapters of the irelay nodes: a task terminal that runs on a node is opened over the
// pinned mutual TLS channel and registered in the PTY registry, so it is attached, written, resized and closed like a
// local one.
package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"iworkflow/internal/core/relayproto"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	"iworkflow/internal/modules/terminal/domain/ports/outbound"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/pty"
)

const (
	// lookupTimeout bounds the registry read that finds the address of a node.
	lookupTimeout time.Duration = 5 * time.Second
	// openTimeout bounds how long a node may take to start the program and answer the open. After the answer the stream
	// lives as long as its session, so the bound no longer applies.
	openTimeout time.Duration = 20 * time.Second
	// idleConnTimeout closes the connections a node is no longer using, so a removed node does not keep sockets open.
	idleConnTimeout time.Duration = 90 * time.Second
)

// Sessions registers a program that runs on another PC in the registry of the terminal sessions. The PTY adapter
// implements it.
type Sessions interface {
	AdoptRemote(meta models.TerminalSession, stream pty.RemoteStream) (models.TerminalSession, error)
}

// Terminals opens the terminals of the tasks that run on an irelay node. It dials the node with the identity of this PC,
// pinned to the node's certificate; the node starts its login shell in the task folder, and the stream becomes a session
// of the registry. This PC never spawns a process for it.
type Terminals struct {
	sessions Sessions
	nodes    outbound.NodeEndpoints
	identity relayproto.Identity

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

var _ outbound.RemoteTerminals = (*Terminals)(nil)

// NewTerminals builds the adapter over the registry of the sessions and the registry of the nodes. identity is the identity
// this PC presents to every node.
func NewTerminals(sessions Sessions, nodes outbound.NodeEndpoints, identity relayproto.Identity) *Terminals {
	return &Terminals{sessions: sessions, nodes: nodes, identity: identity, clients: map[string]nodeClient{}}
}

// Open starts the login shell of the node in target.NodePath and registers its stream as a session. A node that is
// unknown, disabled or unreachable is terminalerrors.ErrNodeNotReady; a refusal the node answers (a folder outside its
// roots, for example) keeps the node's own text.
func (t *Terminals) Open(ctx context.Context, target models.TaskTarget, size models.TerminalSize) (models.TerminalSession, error) {
	return t.open(ctx, target, size, relayproto.TerminalOpen{})
}

// OpenProgram starts program in target.NodePath on the node and registers its stream as a session, as Open does for the
// login shell. The node runs the program with its own environment and its own search for the name: this PC sends no path
// and no secret. A program without a name is refused here, since there is nothing to start.
func (t *Terminals) OpenProgram(ctx context.Context, target models.TaskTarget, size models.TerminalSize, program models.NodeProgram) (models.TerminalSession, error) {
	if program.Name == "" {
		return models.TerminalSession{}, fmt.Errorf("el programa del nodo no tiene nombre")
	}
	return t.open(ctx, target, size, relayproto.TerminalOpen{Name: program.Name, Args: program.Args, Hook: program.Hook})
}

// open dials the node of target and opens request on it in the folder of the target, then registers the stream.
func (t *Terminals) open(ctx context.Context, target models.TaskTarget, size models.TerminalSize, request relayproto.TerminalOpen) (models.TerminalSession, error) {
	client, address, err := t.dial(ctx, target.NodeID)
	if err != nil {
		return models.TerminalSession{}, err
	}
	// The stream outlives the request that opened it: it is detached from that context and only the open is bounded.
	streamCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	bound := time.AfterFunc(openTimeout, cancel)
	request.Path = target.NodePath
	request.Rows = int(size.Rows)
	request.Cols = int(size.Cols)
	term, err := relayproto.OpenTerminal(streamCtx, client, "https://"+address, request)
	if err != nil {
		bound.Stop()
		cancel()
		return models.TerminalSession{}, openError(err)
	}
	if !bound.Stop() {
		// The bound fired after the node answered, so the stream was cancelled before it was handed over.
		_ = term.Close() //nolint:errcheck // the stream is already cancelled; the refusal below is the answer
		cancel()
		return models.TerminalSession{}, fmt.Errorf("%w: el nodo no abrió la terminal a tiempo", terminalerrors.ErrNodeNotReady)
	}
	session, err := t.sessions.AdoptRemote(models.TerminalSession{WorkspaceID: target.WorkspaceID, WorkspaceName: target.Name}, &openedStream{Terminal: term, cancel: cancel})
	if err != nil {
		_ = term.Close() //nolint:errcheck // the session was refused; the stream is closed either way
		cancel()
		return models.TerminalSession{}, err //nolint:wrapcheck // the registry's refusal is a domain error
	}
	return session, nil
}

// dial looks the node up and returns the client that reaches it and its address. Every refusal is not ready.
func (t *Terminals) dial(ctx context.Context, nodeID string) (*http.Client, string, error) {
	if nodeID == "" {
		return nil, "", notReady("la tarea no tiene nodo")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	node, found, err := t.nodes.Lookup(lookupCtx, nodeID)
	if err != nil {
		return nil, "", fmt.Errorf("%w: leer el nodo %s: %w", terminalerrors.ErrNodeNotReady, nodeID, err)
	}
	if !found {
		return nil, "", notReady(fmt.Sprintf("el nodo %s no existe", nodeID))
	}
	if !node.Enabled {
		return nil, "", notReady(fmt.Sprintf("el nodo %s está desactivado", node.Name))
	}
	return t.clientFor(node), node.Address, nil
}

// clientFor returns the client of the node, reusing the one still pinned to the same address and fingerprint.
func (t *Terminals) clientFor(node outbound.NodeEndpoint) *http.Client {
	t.mu.Lock()
	defer t.mu.Unlock()
	if current, ok := t.clients[node.ID]; ok {
		if current.address == node.Address && current.fingerprint == node.Fingerprint {
			return current.client
		}
		if transport, ok := current.client.Transport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
	}
	client := relayproto.NewClient(t.identity, node.Fingerprint)
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.IdleConnTimeout = idleConnTimeout
	}
	t.clients[node.ID] = nodeClient{address: node.Address, fingerprint: node.Fingerprint, client: client}
	return client
}

// openError turns a failed open into the error the caller sees. A refusal the node answered keeps its text; a node that
// could not be reached, or presented another identity or version, is not ready, with the cause.
func openError(err error) error {
	var refused *relayproto.RemoteError
	if errors.As(err, &refused) {
		return fmt.Errorf("el nodo no abrió la terminal: %w", err)
	}
	return fmt.Errorf("%w: el nodo no respondió a abrir la terminal: %w", terminalerrors.ErrNodeNotReady, err)
}

// notReady is the typed refusal of a node that cannot open the terminal now; detail says why, for the user.
func notReady(detail string) error {
	return fmt.Errorf("%w: %s", terminalerrors.ErrNodeNotReady, detail)
}

// openedStream is the stream of an open terminal. Closing it also releases the context the stream was opened with.
type openedStream struct {
	*relayproto.Terminal
	cancel context.CancelFunc
}

// Close ends the stream and releases its context. It is safe to call more than once.
func (s *openedStream) Close() error {
	err := s.Terminal.Close()
	s.cancel()
	if err != nil {
		return fmt.Errorf("close the terminal stream: %w", err)
	}
	return nil
}
