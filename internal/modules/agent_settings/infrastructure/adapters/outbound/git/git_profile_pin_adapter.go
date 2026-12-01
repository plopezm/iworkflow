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
// repository itself (no `.git` entry of its own): the pin is then applied to every repository inside it. A folder that
// is neither a repository nor a container fails as before.
func (a *ProfilePinAdapter) Apply(ctx context.Context, repoDir string, profile *models.ProfileName) error {
	if children := containerChildren(repoDir); len(children) > 0 {
		for _, child := range children {
			if err := a.applyToRepo(ctx, child, profile); err != nil {
				return err
			}
		}
		return nil
	}
	return a.applyToRepo(ctx, repoDir, profile)
}

// containerChildren returns, in name order, the immediate subfolders of dir that hold a `.git` entry, when dir has no
// `.git` entry itself. It is empty for a repository, and for a folder without repositories.
func containerChildren(dir string) []string {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var children []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		child := filepath.Join(dir, entry.Name())
		if _, err := os.Lstat(filepath.Join(child, ".git")); err == nil {
			children = append(children, child)
		}
	}
	return children
}

// applyToRepo pins profile in the common directory of the repository that holds repoDir.
func (a *ProfilePinAdapter) applyToRepo(ctx context.Context, repoDir string, profile *models.ProfileName) error {
	commonDir, err := gitCommonDir(ctx, repoDir)
	if err != nil {
		return err
	}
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
