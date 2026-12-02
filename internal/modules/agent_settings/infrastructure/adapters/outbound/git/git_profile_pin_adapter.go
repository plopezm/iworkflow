// Package git writes the local profile pin into the common git directory of a repository, where
// every worktree of the repository can read it.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// pinDirectory and pinFile locate the pin inside the git common directory.
const (
	pinDirectory = "gentle-ai"
	pinFile      = "profile-pin.json"
)

// ProfilePinAdapter writes or removes `<git-common-dir>/gentle-ai/profile-pin.json`, where the
// common dir is resolved with `git rev-parse --git-common-dir` from the worktree of the task.
type ProfilePinAdapter struct{}

var _ outbound.ProfilePinPort = (*ProfilePinAdapter)(nil)

// NewProfilePinAdapter builds the adapter.
func NewProfilePinAdapter() *ProfilePinAdapter {
	return &ProfilePinAdapter{}
}

// Apply pins profile for the repository at repoDir, or removes the pin when profile is nil.
//
// A multi-project task launches its agent in a container folder that holds one worktree per repository and is not a
// repository itself: the pin is then applied to every repository inside it. Git decides first whether repoDir is inside
// a repository, so a plain subfolder of a repository still pins the enclosing repository. A folder that is neither a
// repository nor a container fails as before.
//
// A container with no healthy child repository but at least one entry that cannot be inspected fails with those
// inspection errors alone, each naming its entry: they are the real cause, and git's "not a git repository" error for
// the container itself would only add noise.
func (a *ProfilePinAdapter) Apply(ctx context.Context, repoDir string, profile *models.ProfileName) error {
	commonDir, err := gitCommonDir(ctx, repoDir)
	if err == nil {
		return pinIn(commonDir, profile)
	}
	children, inspectErrs, childErr := containerChildren(repoDir)
	if childErr != nil {
		return childErr
	}
	if len(children) == 0 {
		if len(inspectErrs) > 0 {
			return errors.Join(inspectErrs...)
		}
		return err
	}
	return a.applyToChildren(ctx, children, inspectErrs, profile)
}

// applyToChildren applies the pin to every child repository and returns every failure, each named after its folder. The
// inspection failures of the container listing come first, so an entry that could not be inspected is reported too.
//
// Every child is attempted even when one fails. Pinning and removing are idempotent per repository, so a failed child
// needs no rollback of the others: running the same action again converges. Stopping at the first failure would leave
// the later repositories with a stale pin when the action removes it.
//
// A child whose inspection failed is not in children, so it is neither pinned nor unpinned: whether it is a repository is
// unknown. Its error is returned, and running the same action again once the entry is fixed converges.
func (a *ProfilePinAdapter) applyToChildren(ctx context.Context, children []string, inspectErrs []error, profile *models.ProfileName) error {
	failures := append([]error(nil), inspectErrs...)
	for _, child := range children {
		if err := a.applyToRepo(ctx, child, profile); err != nil {
			failures = append(failures, fmt.Errorf("no se pudo aplicar el perfil en %s: %w", filepath.Base(child), err))
		}
	}
	return errors.Join(failures...)
}

// containerChildren returns, in name order, the immediate subfolders of dir that hold a `.git` entry. Symbolic links to
// folders are followed. It is empty when dir has a `.git` entry itself, and when no subfolder is a repository. A folder
// that cannot be listed is an error, so an unreadable container is never mistaken for an empty one.
//
// An entry that cannot be inspected (other than a dangling symbolic link) does not stop the listing: it is left out of
// the children and returned in inspectErrs, each naming the entry, so its healthy siblings are still handled. Because it
// is unknown whether such an entry is a repository, it is neither pinned nor unpinned; the caller reports its error, and
// a rerun after the entry is fixed converges.
func containerChildren(dir string) (children []string, inspectErrs []error, err error) {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return nil, nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, agenterrors.IO(fmt.Errorf("no se pudo leer la carpeta %s: %w", dir, err)) //nolint:wrapcheck // domain constructor returns a domain error
	}
	for _, entry := range entries {
		child := filepath.Join(dir, entry.Name())
		info, err := os.Stat(child)
		if errors.Is(err, fs.ErrNotExist) {
			continue // a dangling symbolic link is not a repository
		}
		if err != nil {
			inspectErrs = append(inspectErrs, agenterrors.IO(fmt.Errorf("no se pudo revisar %s: %w", child, err))) //nolint:wrapcheck // domain constructor returns a domain error
			continue
		}
		if !info.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(child, ".git")); err == nil {
			children = append(children, child)
		}
	}
	return children, inspectErrs, nil
}

// applyToRepo pins profile in the common directory of the repository that holds repoDir.
func (a *ProfilePinAdapter) applyToRepo(ctx context.Context, repoDir string, profile *models.ProfileName) error {
	commonDir, err := gitCommonDir(ctx, repoDir)
	if err != nil {
		return err
	}
	return pinIn(commonDir, profile)
}

// pinIn writes the pin in commonDir, or removes it when profile is nil.
func pinIn(commonDir string, profile *models.ProfileName) error {
	pinPath := filepath.Join(commonDir, pinDirectory, pinFile)
	if profile != nil {
		return writePin(pinPath, *profile)
	}
	return removePin(pinPath)
}

func gitCommonDir(ctx context.Context, repoDir string) (string, error) {
	command := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--git-common-dir")
	output, err := command.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", agenterrors.IO(fmt.Errorf("git rev-parse --git-common-dir falló: %s", exitErr.Stderr)) //nolint:wrapcheck // domain constructor returns a domain error
		}
		return "", agenterrors.IO(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	raw := strings.TrimSpace(string(output))
	if filepath.IsAbs(raw) {
		return raw, nil
	}
	return filepath.Join(repoDir, raw), nil
}

// pinContent is the file gentle-pi reads; its layout must not change.
func pinContent(profile models.ProfileName) []byte {
	var content bytes.Buffer
	content.WriteString("{\n")
	content.WriteString("  \"kind\": \"gentle-pi.agent_model_profile_pin\",\n")
	content.WriteString("  \"version\": 1,\n")
	content.WriteString("  \"profile\": \"" + profile.String() + "\"\n")
	content.WriteString("}\n")
	return content.Bytes()
}

// writePin writes the pin through a temporary file so readers never see a half-written pin.
func writePin(pinPath string, profile models.ProfileName) error {
	if err := os.MkdirAll(filepath.Dir(pinPath), 0o755); err != nil {
		return agenterrors.IO(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	tmpPath := strings.TrimSuffix(pinPath, filepath.Ext(pinPath)) + ".tmp"
	if err := os.WriteFile(tmpPath, pinContent(profile), 0o644); err != nil { //nolint:gosec // the pin is not a secret
		return agenterrors.IO(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	if err := os.Rename(tmpPath, pinPath); err != nil {
		return agenterrors.IO(err) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return nil
}

// removePin deletes the pin; a missing pin is not an error.
func removePin(pinPath string) error {
	err := os.Remove(pinPath)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return agenterrors.IO(err) //nolint:wrapcheck // domain constructor returns a domain error
}
