package guard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// MaxSummaryBytes bounds the human-readable summary of a request the user reads.
const MaxSummaryBytes int = 1024

// ActionTool is a call of a bot tool that writes outside the bot's profile (an integration, a workspace, a task). Its target
// is the scope and the digest of the arguments (see ToolRequestTarget). It is not path-confined, and a grant of any other
// action never covers it.
const ActionTool Action = "tool"

// maxToolScopeBytes bounds a scope, which is stored and shown to the user.
const maxToolScopeBytes int = 256

// toolArgsPrefix starts the detail of a tool target: the SHA-256 of the arguments, in hexadecimal.
const toolArgsPrefix string = "args sha256="

// ToolRequestTarget returns the target of a tool call. A scope is "integration:action:resource" (for example
// "integrations:github.create_issue:owner/repo"): its parts are non-empty and use letters, digits and ._/@+- only, so a
// scope never holds the separator of a target. The arguments are JSON; they are compacted (insignificant whitespace is not
// part of the request) and only their SHA-256 is kept, so the target never carries the arguments as text. A one-time answer
// covers this exact target; an always answer covers the scope alone (see GrantTargetFor).
func ToolRequestTarget(scope string, args []byte) (string, error) {
	if !validToolScope(scope) {
		return "", fmt.Errorf("%w: tool scope must be integration:action:resource, with letters, digits and ._/@+- only", ErrInvalidRequest)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, args); err != nil {
		return "", fmt.Errorf("%w: tool arguments are not JSON: %w", ErrInvalidRequest, err)
	}
	sum := sha256.Sum256(compact.Bytes())
	return scope + httpDetailSeparator + toolArgsPrefix + hex.EncodeToString(sum[:]), nil
}

// ToolScopeOf returns the scope of a tool target: the part before the arguments digest.
func ToolScopeOf(target string) string {
	scope, _, _ := strings.Cut(target, httpDetailSeparator)
	return scope
}

// coversTool reports whether a grant on granted allows the tool target. A one-time grant holds the whole target, so it covers
// that exact call. An always grant holds the scope alone, so it covers every call of that scope and no other scope.
func coversTool(granted, target string) bool {
	if !validToolTarget(target) {
		return false
	}
	if strings.Contains(granted, httpDetailSeparator) {
		return granted == target
	}
	return granted == ToolScopeOf(target)
}

// validToolTarget reports whether target is a scope followed by the digest of the arguments.
func validToolTarget(target string) bool {
	scope, detail, found := strings.Cut(target, httpDetailSeparator)
	if !found || !validToolScope(scope) {
		return false
	}
	digest, ok := strings.CutPrefix(detail, toolArgsPrefix)
	if !ok || len(digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// validToolScope reports whether scope has at least two non-empty parts separated by ':', each made of letters, digits and
// ._/@+- only, and is short enough to show.
func validToolScope(scope string) bool {
	if scope == "" || len(scope) > maxToolScopeBytes {
		return false
	}
	parts := strings.Split(scope, ":")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !isToolScopeRune(r) {
				return false
			}
		}
	}
	return true
}

func isToolScopeRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	switch r {
	case '.', '_', '/', '@', '+', '-':
		return true
	}
	return false
}

// onceOnlyToolScopes are the scopes of the actions that start or drive an agent. A bot's answer to them is one time only: no always
// grant covers them, and an always answer to them is refused.
var onceOnlyToolScopes = []string{"tasks:launch", "tasks:start", "tasks:send"}

// OnceOnlyRequest reports whether a request of action on target may be allowed one time only: a tool request whose scope starts or
// drives an agent. The screen offers no allow-always answer for it.
func OnceOnlyRequest(action Action, target string) bool {
	if action != ActionTool || !validToolTarget(target) {
		return false
	}
	return onceOnlyScope(ToolScopeOf(target))
}

// IgnoredGrant reports whether a stored grant covers nothing: an always grant for an agent-starting scope. Such grants predate the
// rule that those scopes take one-time answers only; they are kept (the user can revoke them) but never allow an action.
func IgnoredGrant(action Action, target string, once bool) bool {
	return action == ActionTool && !once && onceOnlyScope(target)
}

// onceOnlyScope reports whether a scope (with or without its arguments digest) is one of the once-only scopes.
func onceOnlyScope(scope string) bool {
	parts := strings.Split(scope, ":")
	if len(parts) < 2 {
		return false
	}
	prefix := parts[0] + ":" + parts[1]
	for _, once := range onceOnlyToolScopes {
		if prefix == once {
			return true
		}
	}
	return false
}
