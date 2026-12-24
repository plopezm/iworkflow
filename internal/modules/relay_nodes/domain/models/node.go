// Package models holds the entities of the relay nodes module.
package models

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
)

const (
	maxNameRunes     int = 60
	fingerprintBytes int = 64
	maxPort          int = 65535
)

// Node is a remote irelay the master can run tasks on. Its fingerprint is the pinned certificate hash: the master
// never talks to a certificate other than that one.
type Node struct {
	id          string
	name        string
	address     string
	fingerprint string
	enabled     bool
	createdAt   time.Time
}

// NewNode validates and builds a node. The fingerprint is normalized to lowercase hex, and colons or spaces a
// person may paste from another tool are dropped.
func NewNode(id string, name string, address string, fingerprint string, enabled bool, createdAt time.Time) (Node, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxNameRunes {
		return Node{}, nerrors.ErrInvalidName
	}
	address = strings.TrimSpace(address)
	if err := validateAddress(address); err != nil {
		return Node{}, err
	}
	fingerprint = normalizeFingerprint(fingerprint)
	if !isHex(fingerprint) || len(fingerprint) != fingerprintBytes {
		return Node{}, nerrors.ErrInvalidFingerprint
	}
	return Node{id: id, name: name, address: address, fingerprint: fingerprint, enabled: enabled, createdAt: createdAt}, nil
}

func validateAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || strings.ContainsAny(host, " /\\") {
		return fmt.Errorf("%q: %w", address, nerrors.ErrInvalidAddress)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > maxPort {
		return fmt.Errorf("%q: %w", address, nerrors.ErrInvalidAddress)
	}
	return nil
}

func normalizeFingerprint(raw string) string {
	replacer := strings.NewReplacer(":", "", " ", "")
	return strings.ToLower(replacer.Replace(strings.TrimSpace(raw)))
}

func isHex(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ID returns the stable identifier.
func (n Node) ID() string { return n.id }

// Name returns the display name.
func (n Node) Name() string { return n.name }

// Address returns host:port of the node.
func (n Node) Address() string { return n.address }

// Fingerprint returns the pinned lowercase hex SHA-256 of the node certificate.
func (n Node) Fingerprint() string { return n.fingerprint }

// Enabled reports whether the master may dial the node; a revoked node is disabled.
func (n Node) Enabled() bool { return n.enabled }

// CreatedAt returns when the node was added.
func (n Node) CreatedAt() time.Time { return n.createdAt }

// State is the connection state of a node as seen by the master.
type State string

// Connection states.
const (
	StateOnline       State = "online"
	StateOffline      State = "offline"
	StateRevoked      State = "revoked"
	StateUntrusted    State = "untrusted"
	StateIncompatible State = "incompatible"
)

// Status is the result of probing one node.
type Status struct {
	NodeID string
	State  State
	// Detail is a short machine-neutral reason (the error text) shown next to a non-online state.
	Detail string
}
