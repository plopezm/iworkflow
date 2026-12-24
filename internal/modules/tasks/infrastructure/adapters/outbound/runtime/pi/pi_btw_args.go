package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

const (
	// btwReadOnlyTools are the only tools a fork of pi may use: it reads and searches the worktree, and never writes it.
	btwReadOnlyTools = "read,grep,find,ls"
	// btwSessionMaxLineBytes bounds one line of a session file read for its provider. A longer line fails the read.
	btwSessionMaxLineBytes = 16 << 20
	// btwBridgeProvider is the provider that comes from the pi-claude-bridge package, not from pi itself.
	btwBridgeProvider = "claude-bridge"
	// btwBridgePackage is the folder of that package in the npm folder of the agent directory.
	btwBridgePackage = "pi-claude-bridge"
)

// BtwConfig says where a fork finds the extensions of the providers that come from packages.
type BtwConfig struct {
	// AgentDir is the agent directory of pi (PI_CODING_AGENT_DIR, or ~/.pi/agent): its npm folder holds the packages.
	AgentDir string
	// Extensions replaces the discovery: when set, every fork loads exactly these extensions (IWF_PI_BTW_EXTENSIONS).
	Extensions []string
}

// btwArgs returns the arguments of one read-only fork. It forks sessionFile into sessionDir, a folder of its own, so the
// source session is never written. Only the given extensions load: -ne turns off the discovered and configured ones,
// and -ns the skills. The question is not an argument: it is sent on stdin. It returns a fresh slice on every call.
func btwArgs(sessionFile string, sessionDir string, extensions []string) []string {
	args := []string{"-ne", "-ns"}
	for _, extension := range extensions {
		args = append(args, "-e", extension)
	}
	return append(args,
		"--fork", sessionFile,
		"--session-dir", sessionDir,
		"--tools", btwReadOnlyTools,
		"--mode", "json", "-p",
	)
}

// btwExtensions returns the extensions a fork of a session with provider loads. The configuration wins when it names
// some. Otherwise only a provider that comes from a package loads one: the built-in providers need none.
func btwExtensions(config BtwConfig, provider string) []string {
	if len(config.Extensions) > 0 {
		return slices.Clone(config.Extensions)
	}
	if provider == btwBridgeProvider && config.AgentDir != "" {
		return []string{filepath.Join(config.AgentDir, "npm", "node_modules", btwBridgePackage)}
	}
	return nil
}

// sessionProvider returns the provider of the model the session keeps: the one of its last model change. It is empty
// when the session never changed its model.
func sessionProvider(sessionFile string) (string, error) {
	file, err := os.Open(sessionFile)
	if err != nil {
		return "", err //nolint:wrapcheck // the caller names the session in its message
	}
	defer closeQuietly(file)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), btwSessionMaxLineBytes)
	provider := ""
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"model_change"`)) {
			continue
		}
		var entry struct {
			Type     string `json:"type"`
			Provider string `json:"provider"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Type == "model_change" && entry.Provider != "" {
			provider = entry.Provider
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err //nolint:wrapcheck // the caller names the session in its message
	}
	return provider, nil
}
