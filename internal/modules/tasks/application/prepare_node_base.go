//nolint:wrapcheck // Port errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// PreparedNodeBase is the base of a task packed for an irelay node: the bundle file, the commit it delivers and where
// the base came from (origin or local).
type PreparedNodeBase struct {
	BundlePath string
	Tip        string
	Kind       outbound.BaseKind
}

// PrepareNodeBase packs the base branch of the task repository for a node that already has nodeTips. The bundle is
// written into dir, a folder the caller owns and deletes once the transfer is done. It only checks its inputs and
// delegates to the bundler port; the errors of the port (ErrNodeBaseMissing, ErrNodeBundleEmpty) come back unchanged.
func PrepareNodeBase(ctx context.Context, bundler outbound.NodeBundler, repo TaskRepo, nodeTips []string, dir string) (PreparedNodeBase, error) {
	if strings.TrimSpace(repo.BaseBranch) == "" {
		return PreparedNodeBase{}, fmt.Errorf("%w: la tarea no tiene rama base", outbound.ErrNodeBaseMissing)
	}
	if strings.TrimSpace(repo.RepoPath) == "" {
		return PreparedNodeBase{}, errors.New("falta el repositorio de la tarea")
	}
	if strings.TrimSpace(dir) == "" {
		return PreparedNodeBase{}, errors.New("falta la carpeta del paquete")
	}
	bundle, err := bundler.BundleBase(ctx, repo.RepoPath, repo.BaseBranch, nodeTips, dir)
	if err != nil {
		return PreparedNodeBase{}, err
	}
	return PreparedNodeBase{BundlePath: bundle.Path, Tip: bundle.Tip, Kind: bundle.Kind}, nil
}
