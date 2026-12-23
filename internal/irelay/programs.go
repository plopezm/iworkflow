package irelay

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
)

// Programs finds the agent programs a launch names. An operator override (irelay --agent-bin name=path) is the file the
// node runs for that name; any other name is looked up on the node's PATH, as before. The master never sends a path: it
// names a program, and the node decides where it is.
type Programs struct {
	overrides map[string]string
}

// NewPrograms checks the overrides and returns the programs they describe. A name is not empty and has no separator, no
// `=` and no space; a path is not empty and is absolute, so a relative path never resolves against the working folder of
// the node.
func NewPrograms(overrides map[string]string) (Programs, error) {
	for name, path := range overrides {
		if name == "" || strings.ContainsAny(name, `/\=`) || strings.IndexFunc(name, unicode.IsSpace) >= 0 {
			return Programs{}, fmt.Errorf("agent program name %q must be a name without a path, a space or '=' (use name=path)", name)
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

// Available reports whether the program name can run on this node: an override that names an executable file, or a name on
// the PATH. A launch of a program that is not available is refused before anything starts.
func (p Programs) Available(name string) bool {
	if path, ok := p.overrides[name]; ok {
		return runnableFile(path)
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// Unusable returns the names of the overrides whose file cannot run, sorted, so the startup can name them.
func (p Programs) Unusable() []string {
	var names []string
	for name := range p.overrides {
		if !p.Available(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// runnableFile reports whether path is a regular file that can be run. Windows has no execute bit, so there a regular file
// is what can run.
func runnableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}
