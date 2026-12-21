package api

import "strings"

// claudeArgs is what one print-mode call of the CLI depends on. The prompt is not here: it goes on stdin, so it never
// shows in a process listing and has no argument size limit.
type claudeArgs struct {
	// Model is the model name or alias; empty leaves the CLI default.
	Model string
	// Effort is low, medium or high; empty leaves the CLI default.
	Effort string
	// System replaces the CLI's default system prompt with the bot's own.
	System string
}

// claudeArgv builds the arguments of one call. Every flag is part of the boundary between a bot and the CLI:
//   - -p --output-format json: one result object on stdout, no interactive UI.
//   - --safe-mode: no CLAUDE.md, hooks, skills, plugins or MCP servers; the login and the model still work. --bare is not
//     used, because it refuses the subscription login.
//   - --setting-sources "": no user, project or local settings file.
//   - --tools "": no built-in tool (no Bash, Edit, Read, WebFetch). Tool calls are emulated in the prompt instead.
//   - --strict-mcp-config without --mcp-config: no MCP server at all.
//   - --disable-slash-commands: no skill or command.
//   - --no-session-persistence: the call leaves no session behind.
//   - --permission-mode dontAsk with --permission-prompts none: anything that would ask for permission is refused.
//   - --system-prompt: replaces the default prompt with the bot's own.
//
// The spellings were checked against the installed CLI with --help and a --version parse; no prompt was sent.
func claudeArgv(args claudeArgs) []string {
	argv := []string{
		"-p", "--output-format", "json",
		"--safe-mode",
		"--setting-sources", "",
		"--tools", "",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--no-session-persistence",
		"--permission-mode", "dontAsk",
		"--permission-prompts", "none",
		// The value is joined to its flag, so a value that starts with a dash cannot be read as another option.
		"--system-prompt=" + args.System,
	}
	if args.Model != "" {
		argv = append(argv, "--model="+args.Model)
	}
	if args.Effort != "" {
		argv = append(argv, "--effort="+args.Effort)
	}
	return argv
}

// claudeEnv is the environment of one call: the variables that let the CLI find the user's own login and run, and no
// other. Keys, tokens and endpoint overrides are dropped on purpose, so the subscription login is the one used. The
// result is never nil: a nil Env would hand the child the whole environment.
func claudeEnv(environ []string) []string {
	env := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, found := strings.Cut(entry, "=")
		if found && keepsClaudeEnv(name) {
			env = append(env, entry)
		}
	}
	return env
}

// keepsClaudeEnv names the variables that locate the login, the binaries and the locale. Windows names are listed too.
func keepsClaudeEnv(name string) bool {
	switch name {
	case "HOME", "PATH", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR", "CLAUDE_CONFIG_DIR",
		"USERPROFILE", "APPDATA", "LOCALAPPDATA", "SYSTEMROOT", "TEMP", "TMP",
		// A machine that reaches the network through a proxy or a company CA needs these for the CLI to connect.
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS":
		return true
	}
	return strings.HasPrefix(name, "XDG_")
}
