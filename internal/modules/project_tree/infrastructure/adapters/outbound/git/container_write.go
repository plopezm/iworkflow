//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package git

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"iworkflow/internal/core/gitx"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// containerPath splits a path of a container request into the child repository it names and the
// rest of it, relative to that repository (pure). ok is false when the path does not name a path
// inside a child repository: its first segment is not a child, or nothing follows the child folder.
func containerPath(children []string, path string) (string, string, bool) {
	child, rest, found := strings.Cut(path, "/")
	if !found || rest == "" || !slices.Contains(children, child) {
		return "", "", false
	}
	return child, rest, true
}

// routeContainerPaths validates every path and groups the rest of each one by the child repository
// it belongs to. A path outside the child repositories is PathNotFound, the error a missing path
// gives, so no git error text reaches the user. Nothing is routed unless every path is valid.
func routeContainerPaths(children []string, paths []string) (map[string][]string, error) {
	routed := make(map[string][]string, len(children))
	for _, path := range paths {
		if path == "" {
			return nil, treeerrors.InvalidPath(path)
		}
		if err := models.ValidateRelative(path); err != nil {
			return nil, err
		}
		child, rest, ok := containerPath(children, path)
		if !ok {
			return nil, treeerrors.PathNotFound(path)
		}
		routed[child] = append(routed[child], rest)
	}
	return routed, nil
}

// writeContainer runs write in every child repository of a container, in directory-name order. With
// no paths every child gets the whole-repository request; otherwise each child gets the rests of its
// own paths. The first failure stops the run.
func writeContainer(
	ctx context.Context,
	root string,
	children []string,
	paths []string,
	write func(ctx context.Context, dir string, paths []string) error,
) error {
	if len(paths) == 0 {
		for _, child := range children {
			if err := write(ctx, filepath.Join(root, child), nil); err != nil {
				return err
			}
		}
		return nil
	}
	routed, err := routeContainerPaths(children, paths)
	if err != nil {
		return err
	}
	for _, child := range children {
		rests, ok := routed[child]
		if !ok {
			continue
		}
		if err := write(ctx, filepath.Join(root, child), rests); err != nil {
			return err
		}
	}
	return nil
}

// discardContainer discards paths of a container. Every path is checked against the changes of the
// whole container before any repository is touched, so one unknown path changes nothing. The
// repositories are then discarded in order and their errors are joined, as for a single repository.
func (a *StatusAdapter) discardContainer(ctx context.Context, root string, children []string, paths []string) error {
	if len(paths) == 0 {
		return treeerrors.InvalidPath("")
	}
	routed, err := routeContainerPaths(children, paths)
	if err != nil {
		return err
	}
	changes, err := a.Changes(ctx, root)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(changes))
	for _, change := range changes {
		known[change.Path] = struct{}{}
	}
	for _, path := range paths {
		if _, ok := known[path]; !ok {
			return treeerrors.PathNotFound(path)
		}
	}
	var failures []error
	for _, child := range children {
		if rests, ok := routed[child]; ok {
			failures = append(failures, a.Discard(ctx, filepath.Join(root, child), rests))
		}
	}
	return errors.Join(failures...)
}

// baseContentContainer returns the HEAD content of a path of a container. A path outside the child
// repositories has no HEAD content, as a file git does not know has none.
func (a *StatusAdapter) baseContentContainer(ctx context.Context, root string, children []string, relative string) (*string, error) {
	child, rest, ok := containerPath(children, relative)
	if !ok {
		return nil, nil
	}
	return a.BaseContent(ctx, filepath.Join(root, child), rest)
}

// commitContainer commits the staged changes of every child repository with the same message, in
// directory-name order. Repositories with nothing staged are skipped. When nothing is staged in any
// of them, the first repository reports it exactly as it does alone. A commit cannot be undone, so
// the first failure stops the run and its error names the failing repository and the ones committed.
func commitContainer(ctx context.Context, root string, children []string, message string) error {
	var staged []string
	for _, child := range children {
		names, err := gitx.RunRaw(ctx, filepath.Join(root, child), "diff", "--cached", "--name-only")
		if err != nil {
			return containerCommitFailure(child, err.Error(), nil)
		}
		if !names.Success {
			return containerCommitFailure(child, commitFailureReason(names.Stderr, names.Stdout), nil)
		}
		if names.Stdout != "" {
			staged = append(staged, child)
		}
	}
	if len(staged) == 0 {
		return commitRepo(ctx, filepath.Join(root, children[0]), message)
	}
	var committed []string
	for _, child := range staged {
		output, err := gitx.RunRaw(ctx, filepath.Join(root, child), "commit", "-q", "-m", message)
		if err != nil {
			return containerCommitFailure(child, err.Error(), committed)
		}
		if !output.Success {
			return containerCommitFailure(child, commitFailureReason(output.Stderr, output.Stdout), committed)
		}
		committed = append(committed, child)
	}
	return nil
}

// containerCommitFailure says which repository failed to commit and which were already committed
// (pure). The texts stay in the shape of the other commit errors.
func containerCommitFailure(child string, reason string, committed []string) error {
	done := "ninguno"
	if len(committed) > 0 {
		done = strings.Join(committed, ", ")
	}
	return treeerrors.CommitFailed(child + ": " + reason + " (ya con commit: " + done + ")")
}
