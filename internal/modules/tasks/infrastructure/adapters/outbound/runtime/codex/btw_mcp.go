package codex

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"iworkflow/internal/core/env"
	"iworkflow/internal/core/sidechannel"
)

const (
	// btwSystemCodexConfig is the system config of codex. It is read as one more layer of the fork's config.
	btwSystemCodexConfig = "/etc/codex/config.toml"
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
}

// overrideArgs returns the `-c` arguments that disable each MCP server of the config files the fork loads in cwd. The fork
// gets the environment forkEnv, which the login shell filters: codex in it reads the home of HOME, while CODEX_HOME of the
// host is read too, so no config the fork could load is missed. A config that cannot be read, or a name that cannot be
// written, is an error: the caller must not start the fork then.
func (c btwMCPConfig) overrideArgs(cwd string, forkEnv []env.Var, hostEnv []env.Var) ([]string, error) {
	paths, err := c.configPaths(cwd, forkEnv, hostEnv)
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

// configPaths returns the config files the fork may load in cwd: the config of each codex home, the system config, and the
// .codex/config.toml of the folder and of each of its parents. A file that does not exist is harmless and is listed anyway.
func (c btwMCPConfig) configPaths(cwd string, forkEnv []env.Var, hostEnv []env.Var) ([]string, error) {
	fork := getenvOf(forkEnv)
	host := getenvOf(hostEnv)
	if fork("CODEX_HOME") == "" && fork("HOME") == "" {
		return nil, errors.New("el entorno del fork no tiene HOME, así que no se localiza la configuración de codex")
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("la carpeta %s no tiene una ruta absoluta: %w", cwd, err)
	}
	paths := []string{filepath.Join(sidechannel.CodexHome(fork), btwCodexConfigFile)}
	if home := host("CODEX_HOME"); home != "" {
		paths = append(paths, filepath.Join(home, btwCodexConfigFile))
	}
	if c.systemConfig != "" {
		paths = append(paths, c.systemConfig)
	}
	for dir := absCwd; ; {
		paths = append(paths, filepath.Join(dir, btwProjectDir, btwCodexConfigFile))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return uniquePaths(paths), nil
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

// uniquePaths keeps the first occurrence of each path, in order.
func uniquePaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		clean := filepath.Clean(path)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// mcpServerNames returns the names of the MCP servers that the config file at path defines. A missing file defines none. A
// file that cannot be read, does not parse, or whose mcp_servers is not a table is an error.
func mcpServerNames(path string) ([]string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is a codex config the fork loads, read only for its server names
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("no se puede leer %s: %w", path, err)
	}
	doc := map[string]any{}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s no es TOML válido: %w", path, err)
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
