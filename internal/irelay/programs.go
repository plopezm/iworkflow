package irelay

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Programs finds the agent programs a launch names. An operator override (irelay --agent-bin name=path) is the file the
// node runs for that name; any other name is looked up on the node's PATH, as before. The master never sends a path: it
// names a program, and the node decides where it is.
type Programs struct {
	overrides map[string]string
}

// NewPrograms checks the overrides and returns the programs they describe. A name is not empty and has no separator or
// `=`; a path is not empty and is absolute, so a relative path never resolves against the working folder of the node.
func NewPrograms(overrides map[string]string) (Programs, error) {
	for name, path := range overrides {
		if name == "" || strings.ContainsAny(name, `/\=`) {
			return Programs{}, fmt.Errorf("agent program name %q must be a name without a path or '=' (use name=path)", name)
		}
		if path == "" || !filepath.IsAbs(path) {
			return Programs{}, fmt.Errorf("agent program %s needs an absolute path, got %q", name, path)
		}
	}
	return Programs{overrides: copyOverrides(overrides)}, nil
}

func copyOverrides(overrides map[string]string) map[string]string {
	copied := make(map[string]string, len(overrides))
	for name, path := range overrides {
		copied[name] = path
	}
	return copied
}

// Override returns the operator path of the program name, when there is one.
func (p Programs) Override(name string) (string, bool) {
	path, ok := p.overrides[name]
	return path, ok
}

// Available reports whether the program name can run on this node: an override that names a file, or a name on the PATH.
// A launch of a program that is not available is refused before anything starts.
func (p Programs) Available(name string) bool {
	if path, ok := p.overrides[name]; ok {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	}
	_, err := exec.LookPath(name)
	return err == nil
}
