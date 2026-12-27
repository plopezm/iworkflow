package api

import "strings"

// codexArgs is what one exec call of the Codex CLI depends on. The prompt is not here: it goes on stdin.
type codexArgs struct {
	// Dir is the folder the CLI works in: an empty one made for the call.
	Dir string
	// OutFile receives the last message of the agent: the answer.
	OutFile string
	// Model is the model name; empty leaves the CLI default.
	Model string
	// Effort is low, medium or high; empty leaves the CLI default.
	Effort string
}

// codexDisabledFeatures switch off the tools of the Codex CLI, by the names `codex features list` prints (CLI 0.180.0). The
// read-only sandbox and the empty folder bound what remains. Skills read from CODEX_HOME and the built-in instructions of the
// CLI are not switched off by any feature (see docs/bots.md).
var codexDisabledFeatures = []string{
	"shell_tool", "unified_exec", "apps", "plugins", "remote_plugin", "tool_suggest", "hooks",
	"browser_use", "in_app_browser", "computer_use", "image_generation", "view_image", "goals", "sleep_tool",
}

// codexArgv builds the arguments of one exec call. Every flag is part of the boundary between a bot and the CLI:
//   - exec, the prompt on stdin ("-"): non-interactive.
//   - --ephemeral: no session file is left behind.
//   - --ignore-user-config: no $CODEX_HOME/config.toml, so no MCP server, profile or hook from it. Auth still uses CODEX_HOME.
//   - --ignore-rules: no user or project execpolicy .rules.
//   - --no-read-memories, --no-subagents: no saved memories in the prompt and no subagent tools.
//   - --sandbox=read-only: the commands the model asks for cannot write.
//   - --web-search=disabled: no web search.
//   - --cd, --output-last-message: the empty folder and the file the answer is read from.
//   - --disable=<feature> for each name in codexDisabledFeatures.
//
// Values are joined to their flags, so a value that starts with a dash (a model name the user typed) is never read as a flag.
func codexArgv(args codexArgs) []string {
	argv := []string{
		"exec",
		"--ephemeral",
		"--ignore-user-config",
		"--ignore-rules",
		"--no-read-memories",
		"--no-subagents",
		"--skip-git-repo-check",
		"--sandbox=read-only",
		"--web-search=disabled",
		"--color=never",
		"--cd=" + args.Dir,
		"--output-last-message=" + args.OutFile,
	}
	for _, feature := range codexDisabledFeatures {
		argv = append(argv, "--disable="+feature)
	}
	if args.Model != "" {
		argv = append(argv, "--model="+args.Model)
	}
	if args.Effort != "" {
		argv = append(argv, "--effort="+args.Effort)
	}
	return append(argv, "-")
}

// codexEnv is the environment of one call of the Codex CLI: what locates the user's login (CODEX_HOME included), the binaries
// and the locale. API keys, tokens and endpoint overrides are dropped, so the login the user made is the one used. The result
// is never nil: a nil Env would hand the child the whole environment.
func codexEnv(environ []string) []string {
	env := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, found := strings.Cut(entry, "=")
		if found && keepsCodexEnv(name) {
			env = append(env, entry)
		}
	}
	return env
}

// keepsCodexEnv names the variables the Codex CLI needs to find its login and run. Windows names are listed too.
func keepsCodexEnv(name string) bool {
	switch name {
	case "HOME", "PATH", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR", "CODEX_HOME",
		"USERPROFILE", "APPDATA", "LOCALAPPDATA", "SYSTEMROOT", "TEMP", "TMP",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS":
		return true
	}
	return strings.HasPrefix(name, "XDG_")
}
