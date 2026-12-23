package outbound

import (
	"context"
	"errors"
)

// BaseKind says where the base of a task comes from: a remote-tracking branch (origin/X) or a local branch.
type BaseKind string

const (
	// BaseOrigin is a remote-tracking base ("origin/develop"): the master fetches it before bundling.
	BaseOrigin BaseKind = "origin"
	// BaseLocal is a local branch: its tip includes the commits that were not pushed.
	BaseLocal BaseKind = "local"
)

var (
	// ErrNodeBaseMissing means the base does not exist in the repository of the master.
	ErrNodeBaseMissing = errors.New("la rama base no existe en el PC maestro")
	// ErrNodeBundleEmpty means the node already has every commit of the base, so there is nothing to send.
	ErrNodeBundleEmpty = errors.New("el nodo ya tiene todos los commits de la base")
	// ErrNodeBundleTipMismatch means the bundle written does not deliver the commit that the master resolved as the Tip.
	ErrNodeBundleTipMismatch = errors.New("el paquete no contiene el commit base resuelto")
)

// NodeBundle is the committed history of a base, packed to be sent to an irelay node.
type NodeBundle struct {
	// Path is the bundle file, inside the folder the caller passed to BundleBase.
	Path string
	// Tip is the commit that the bundle delivers under the base name.
	Tip string
	// Kind says where the base came from.
	Kind BaseKind
}

// NodeBundler builds the bundles that carry the base of a task to an irelay node. It never pushes, never reads the
// working tree and never writes credentials. It fetches remotes only to refresh a remote-tracking base.
type NodeBundler interface {
	// BundleBase resolves base in repo and writes its committed history into dir, a folder the caller owns and removes.
	// A remote-tracking base (origin/X) is refreshed from its remote first, so the tip is current; a local base is
	// bundled at its local tip, unpushed commits included. knownTips are commits the node already has: those the master
	// also has become prerequisites, so the bundle carries only what is new; when none is known, the bundle is full.
	// It returns ErrNodeBaseMissing when the base does not exist, ErrNodeBundleEmpty when the node has every commit and
	// ErrNodeBundleTipMismatch when the written bundle does not list Tip as a head. Tip is the commit resolved once.
	BundleBase(ctx context.Context, repo string, base string, knownTips []string, dir string) (NodeBundle, error)
}
