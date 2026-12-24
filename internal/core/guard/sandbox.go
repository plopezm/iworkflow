package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// probeTimeout bounds one self-test run of a sandbox.
const probeTimeout time.Duration = 10 * time.Second

// Confinement says what a sandboxed command may reach.
type Confinement struct {
	// Root is the real absolute directory. It is the only writable location and the working directory.
	Root string
	// AllowNetwork keeps the network reachable; false cuts the command off from it.
	AllowNetwork bool
	// Extra are the assigned directories outside Root that the command may read, and write when their flag is set. Each is
	// mounted at MountPoint(its index).
	Extra []Mount
}

// validate refuses roots that cannot be bound or written safely. "/" is refused: making it writable would expose the
// whole host. Every extra mount must be a clean absolute path too, and not "/".
func (c Confinement) validate() error {
	if !filepath.IsAbs(c.Root) || filepath.Clean(c.Root) != c.Root || strings.ContainsRune(c.Root, 0) {
		return fmt.Errorf("%w: sandbox root must be a clean absolute path", ErrInvalidRoot)
	}
	if c.Root == string(filepath.Separator) {
		return fmt.Errorf("%w: sandbox root must not be the filesystem root", ErrInvalidRoot)
	}
	for _, mount := range c.Extra {
		if !filepath.IsAbs(mount.Path) || filepath.Clean(mount.Path) != mount.Path || strings.ContainsRune(mount.Path, 0) || mount.Path == string(filepath.Separator) {
			return fmt.Errorf("%w: extra root %q must be a clean absolute path other than the filesystem root", ErrInvalidRoot, mount.Path)
		}
	}
	return nil
}

// Sandbox wraps a command so that the operating system confines it.
type Sandbox interface {
	// Name identifies the sandbox in audit events.
	Name() string
	// Wrap returns the argv that runs argv inside the sandbox, confined as conf says.
	Wrap(conf Confinement, argv []string) ([]string, error)
}

// None is the sandbox used when no operating-system sandbox passed its self-test. Commands are not confined; each one
// needs a grant from the guard.
type None struct{}

// Name implements Sandbox.
func (None) Name() string {
	return "none"
}

// Wrap implements Sandbox by returning argv unchanged.
func (None) Wrap(_ Confinement, argv []string) ([]string, error) {
	return append([]string(nil), argv...), nil
}

// DefaultSandboxes returns the operating-system sandboxes this platform may use, in preference order. A candidate is
// listed only when its program is on PATH; it is used only after its self-test passes. Each call returns a new slice.
func DefaultSandboxes() []Sandbox {
	return platformSandboxes()
}

// scrubbedEnv is the only environment a command sees: a fixed PATH, HOME at the root, and the C locale. The parent's
// environment is never inherited.
func scrubbedEnv(root string) []string {
	return []string{"PATH=" + safePath, "HOME=" + root, "LANG=C"}
}

// safePath is the PATH a command sees. It contains only the system directories that sandboxes bind read-only.
const safePath string = "/usr/bin:/bin"

// selfTest runs /bin/true through sb in a fresh, empty root and reports an error unless it exits with status zero. The
// root is created and removed by the test itself.
func selfTest(ctx context.Context, sb Sandbox) (err error) {
	dir, err := os.MkdirTemp("", "guard-sandbox-probe-")
	if err != nil {
		return fmt.Errorf("create probe root for %s: %w", sb.Name(), err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			err = errors.Join(err, fmt.Errorf("remove probe root: %w", rmErr))
		}
	}()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve probe root: %w", err)
	}
	argv, err := sb.Wrap(Confinement{Root: root}, []string{"/bin/true"})
	if err != nil {
		return fmt.Errorf("wrap self-test for %s: %w", sb.Name(), err)
	}
	if len(argv) == 0 {
		return fmt.Errorf("sandbox %s returned an empty command", sb.Name())
	}
	runCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Env = scrubbedEnv(root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("self-test of sandbox %s failed: %w: %s", sb.Name(), err, strings.TrimSpace(string(out)))
	}
	return nil
}
