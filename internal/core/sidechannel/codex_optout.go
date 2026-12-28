package sidechannel

import "strings"

// CodexStatusHooksEnv is the environment variable that opts the codex status hooks out. Its value off (in any case) keeps
// iworkflow from writing the hooks into the codex config, and removes the block it wrote at the next launch. Any other value,
// or none, keeps them on.
const CodexStatusHooksEnv = "IWF_CODEX_STATUS_HOOKS"

// CodexStatusHooksEnabled reports whether the codex status hooks are on, from the environment read by getenv.
func CodexStatusHooksEnabled(getenv func(string) string) bool {
	return !strings.EqualFold(strings.TrimSpace(getenv(CodexStatusHooksEnv)), "off")
}
