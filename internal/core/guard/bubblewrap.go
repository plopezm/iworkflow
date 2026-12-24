package guard

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Bubblewrap confines commands with bwrap, the unprivileged namespace sandbox used on Linux. The argv is built by a
// pure function, so its flags can be checked without running bwrap.
type Bubblewrap struct {
	bin string
}

// NewBubblewrap builds the sandbox for the bwrap program at bin, which must be an absolute path.
func NewBubblewrap(bin string) (Bubblewrap, error) {
	if !filepath.IsAbs(bin) {
		return Bubblewrap{}, fmt.Errorf("%w: bwrap path must be absolute", ErrInvalidConfig)
	}
	return Bubblewrap{bin: bin}, nil
}

// Name implements Sandbox.
func (Bubblewrap) Name() string {
	return "bubblewrap"
}

// Wrap implements Sandbox.
func (b Bubblewrap) Wrap(conf Confinement, argv []string) ([]string, error) {
	if err := conf.validate(); err != nil {
		return nil, err
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("%w: empty command", ErrInvalidRequest)
	}
	return bwrapArgv(b.bin, conf, argv), nil
}

// bwrapArgv returns the bwrap command line that runs argv confined as conf says. Each flag has one purpose:
//
//   - --unshare-all: new user, pid, ipc, uts, mount, cgroup and network namespaces. The network is the only one a
//     command may get back, and only through --share-net.
//   - --share-net: added only when conf.AllowNetwork is set.
//   - --die-with-parent: the sandbox dies with the executor if the executor is killed, so nothing outlives a run.
//   - --new-session: the command gets its own terminal session, so it cannot inject input into a controlling terminal.
//   - --cap-drop ALL: no capabilities inside the namespace.
//   - --clearenv and --setenv: the command sees only PATH, HOME and LANG, whatever the parent passed.
//   - --ro-bind-try on /usr, /bin, /lib, /lib64, /etc: the system is readable and never writable. "try" skips a
//     directory the host does not have (for example /lib64 on some distributions).
//   - --proc, --dev: a fresh procfs and minimal devices, so the host's processes and devices stay hidden.
//   - --tmpfs /tmp: a private scratch directory that is not the host's /tmp.
//   - --bind Root Root: the only writable path. It is bound after the tmpfs so it still wins when Root lies under /tmp.
//   - --ro-bind or --bind of each extra root at MountPoint(i): read-only, or writable when its write flag is set. They
//     come after the tmpfs and the root, so each wins at its own place.
//   - --chdir Root: the working directory is Root.
//
// Anything else on the host is absent from the new root, so reading or writing it fails.
func bwrapArgv(bin string, conf Confinement, argv []string) []string {
	args := []string{bin, "--unshare-all"}
	if conf.AllowNetwork {
		args = append(args, "--share-net")
	}
	args = append(args,
		"--die-with-parent",
		"--new-session",
		"--cap-drop", "ALL",
		"--clearenv",
		"--setenv", "PATH", safePath,
		"--setenv", "HOME", SandboxRoot,
		"--setenv", "LANG", "C",
		"--ro-bind-try", "/usr", "/usr",
		"--ro-bind-try", "/bin", "/bin",
		"--ro-bind-try", "/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/etc", "/etc",
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		"--bind", conf.Root, SandboxRoot,
	)
	args = append(args, extraBinds(conf.Extra)...)
	args = append(args, "--chdir", SandboxRoot, "--")
	// An argument that names the root by its host path, such as a script the policy resolved, is moved to where the
	// root is mounted: the host path does not exist inside the sandbox.
	return append(args, remapRoot(argv, conf.Root, SandboxRoot)...)
}

// extraBinds returns the bwrap flags that mount each extra root at its mount point: read-only, or writable when its write
// flag is set.
func extraBinds(extra []Mount) []string {
	var args []string
	for i, mount := range extra {
		flag := "--ro-bind"
		if mount.Write {
			flag = "--bind"
		}
		args = append(args, flag, mount.Path, MountPoint(i))
	}
	return args
}

// SandboxRoot is where a bot's directory is mounted inside a bubblewrap sandbox, whatever its path on the host. A
// command sees only this path: pwd, HOME and the errors of its own tools never name the host's directory.
const SandboxRoot string = "/bot"

// remapRoot returns argv with every argument that is root, or starts with root and a separator, moved under to.
func remapRoot(argv []string, root, to string) []string {
	out := make([]string, len(argv))
	for i, arg := range argv {
		switch {
		case arg == root:
			out[i] = to
		case strings.HasPrefix(arg, root+string(filepath.Separator)):
			out[i] = to + arg[len(root):]
		default:
			out[i] = arg
		}
	}
	return out
}
