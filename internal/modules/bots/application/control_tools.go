package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// maxControlTitleRunes is the longest title of a new task. A longer one is refused, not cut, so the summary shows it whole.
const maxControlTitleRunes int = 200

// controlIDPattern is the form of the ids the control tools accept: a UUID, as the app creates them. It is also a safe part of a
// scope.
var controlIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validControlID reports whether id has the form the control tools accept.
func validControlID(id string) bool { return controlIDPattern.MatchString(id) }

// digestScopePart is the scope part of a value that is not a safe scope part itself (a folder path): its SHA-256 in hexadecimal.
// An allow-always answer for the digest covers that one value only.
func digestScopePart(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// buildControlCall describes a call of a control tool for the gate: its scope, the summary and the detail, all built from the
// canonical arguments the action will execute. The headline is the text the summary starts with.
func buildControlCall(botID string, scope string, headline string, canonical json.RawMessage) (outbound.ToolCall, error) {
	summary, err := buildSummary(headline, canonical, identityText)
	if err != nil {
		return outbound.ToolCall{}, fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
	}
	detail, err := buildDetail(canonical)
	if err != nil {
		return outbound.ToolCall{}, fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
	}
	return outbound.ToolCall{BotID: botID, Scope: scope, Summary: summary, Detail: detail, Arguments: canonical}, nil
}

// identityText returns s unchanged: the control tools hold no credential that a headline could carry.
func identityText(s string) string { return s }

// ReadableText makes external text, such as a task title or a workspace name, safe to show on one line: white space is collapsed
// and each character a reader cannot see is shown as an escape.
func ReadableText(s string) string { return cleanText(s) }

// BoundControlText cuts the result of a control tool to the size a result may have, and says what was left out.
func BoundControlText(text string) string {
	return cutBytes(text, maxIntegrationResultBytes, controlListNote)
}

// controlListNote says what the list of a control tool left out.
func controlListNote(removed int) string {
	return fmt.Sprintf("\n[truncated: %d bytes left out]", removed)
}
