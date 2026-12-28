package codex

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"iworkflow/internal/core/env"
	"iworkflow/internal/core/sidechannel"
)

const (
	// btwSystemCodexConfig is the system config of codex. It is read as one more layer of the fork's config.
	btwSystemCodexConfig = "/etc/codex/config.toml"
	// btwHomeTimeout bounds the login shell that says which codex home the fork reads.
	btwHomeTimeout = 10 * time.Second
	// btwCodexConfigFile is the file name of a codex config, in a codex home and in the .codex folder of a project.
	btwCodexConfigFile = "config.toml"
	// btwProjectDir is the folder of a project's codex config.
	btwProjectDir = ".codex"
	// btwMCPServersKey is the config table that defines the MCP servers.
	btwMCPServersKey = "mcp_servers"
)

// btwMCPConfig finds the MCP servers that the fork would load from the codex config files, so that every one of them can be
// disabled for the fork. systemConfig is the system config path, or "" when the layer is not read.
type btwMCPConfig struct {
	systemConfig string
	// loginHome returns the CODEX_HOME that codex reads through the login shell of the fork, or "" when the profile sets none.
	loginHome func(host []env.Var) (string, error)
}

// overrideArgs returns the `-c` arguments that disable each MCP server of the config files the fork loads in cwd. The fork
// gets the environment forkEnv, which the login shell filters, so codex in it reads the codex home of HOME. A config that
// cannot be read, or a name that cannot be written, is an error: the caller must not start the fork then.
func (c btwMCPConfig) overrideArgs(cwd string, forkEnv []env.Var) ([]string, error) {
	paths, err := c.configPaths(cwd, forkEnv)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, path := range paths {
		found, err := mcpServerNames(path)
		if err != nil {
			return nil, err
		}
		names = append(names, found...)
	}
	slices.Sort(names)
	return btwMCPOverrideArgs(slices.Compact(names))
}

// configPaths returns the config files the fork loads in cwd: the config of its codex home, the system config, and the
// .codex/config.toml of each project folder that codex loads for cwd (see projectLayers).
func (c btwMCPConfig) configPaths(cwd string, forkEnv []env.Var) ([]string, error) {
	fork := getenvOf(forkEnv)
	if fork("CODEX_HOME") == "" && fork("HOME") == "" {
		return nil, errors.New("el entorno del fork no tiene HOME, así que no se localiza la configuración de codex")
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("la carpeta %s no tiene una ruta absoluta: %w", cwd, err)
	}
	home := filepath.Join(sidechannel.CodexHome(fork), btwCodexConfigFile)
	user, err := readTOML(home)
	if err != nil {
		return nil, err
	}
	paths := []string{home}
	if c.systemConfig != "" {
		paths = append(paths, c.systemConfig)
	}
	return append(paths, projectLayers(absCwd, user)...), nil
}

// projectLayers returns the .codex/config.toml files codex loads for cwd: from the project (the nearest folder with a .git, or
// cwd) down, each folder trusted by its own [projects] entry, or by the one above when it has none. Keys match the path or its real path.
func projectLayers(cwd string, doc map[string]any) []string {
	projects, _ := doc["projects"].(map[string]any)
	chain := []string{cwd}
	for dir := cwd; ; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			chain = chain[:1]
			break
		}
		dir = parent
		chain = append(chain, dir)
	}
	trusted := false
	var layers []string
	for i := len(chain) - 1; i >= 0; i-- {
		dir := chain[i]
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			real = dir
		}
		for _, key := range []string{dir, real} {
			if entry, ok := projects[key].(map[string]any); ok {
				if level, ok := entry["trust_level"].(string); ok {
					trusted = level == "trusted"
				}
			}
		}
		if trusted {
			layers = append(layers, filepath.Join(dir, btwProjectDir, btwCodexConfigFile))
		}
	}
	return layers
}

// loginCodexHome asks the login shell the fork runs in which CODEX_HOME codex reads: the same invocation as the fork, running
// printenv, so a CODEX_HOME that the user's profile exports is the one whose servers are disabled. It returns "" when the
// profile exports none (printenv exits 1 for an unset variable). Profile output before the value is ignored: the value is the
// last line.
func loginCodexHome(host []env.Var) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), btwHomeTimeout)
	defer cancel()
	invocation := env.LoginShellInvocation("printenv", []string{"CODEX_HOME"}, host)
	cmd := exec.CommandContext(ctx, invocation.Shell, invocation.Args...) //nolint:gosec // the shell and its arguments are the fork's own launch
	cmd.Env = env.Strings(invocation.Env)
	cmd.WaitDelay = btwWaitDelay
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("la shell de inicio no dijo qué CODEX_HOME usa codex: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}

// getenvOf returns a lookup over vars.
func getenvOf(vars []env.Var) func(string) string {
	values := make(map[string]string, len(vars))
	for _, entry := range vars {
		values[entry.Key] = entry.Value
	}
	return func(key string) string {
		return values[key]
	}
}

// readTOML parses the config file at path. A missing file, or a path under a regular file, is empty: codex loads none.
func readTOML(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is a codex config the fork loads, read only for its server names
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("no se puede leer %s: %w", path, err)
	}
	doc := map[string]any{}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s no es TOML válido: %w", path, err)
	}
	return doc, nil
}

// mcpServerNames returns the names of the MCP servers that the config file at path defines. A missing file defines none. A
// file that cannot be read, does not parse, or whose mcp_servers is not a table is an error.
func mcpServerNames(path string) ([]string, error) {
	doc, err := readTOML(path)
	if err != nil {
		return nil, err
	}
	value, present := doc[btwMCPServersKey]
	if !present {
		return nil, nil
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("en %s, %s no es una tabla", path, btwMCPServersKey)
	}
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	return names, nil
}

// btwMCPOverrideArgs returns the `-c` arguments that set enabled = false for each server name. The names share one table:
// codex keeps only the last `-c` of a key, so one flag per server would drop all but one of them. Each name is a quoted TOML
// key, so a dot, a space, a quote or a backslash in it is read back as the name itself. A name that cannot be written is an
// error. No names give no arguments.
func btwMCPOverrideArgs(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	entries := make([]string, 0, len(names))
	for _, name := range names {
		key, err := tomlBasicKey(name)
		if err != nil {
			return nil, err
		}
		entries = append(entries, key+"={enabled=false}")
	}
	return []string{"-c", btwMCPServersKey + "={" + strings.Join(entries, ",") + "}"}, nil
}

// tomlBasicKey returns name as a quoted TOML key. Only the characters a basic string escapes are written escaped; a control
// character or an invalid UTF-8 byte has no such form here, so it is an error.
func tomlBasicKey(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", fmt.Errorf("el nombre de un servidor MCP %q no es UTF-8 válido", name)
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range name {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x20 || r == 0x7f:
			return "", fmt.Errorf("el nombre de un servidor MCP %q tiene un carácter de control", name)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
