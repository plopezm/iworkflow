package components

import (
	"strconv"

	"github.com/a-h/templ"
)

// Routes of the card. The handlers mount these exact paths.
const (
	nodesPath     = "/relay/nodes"
	nodesListPath = "/relay/nodes/list"
	// cardID is the swap target: every action replaces the whole card.
	cardID = "relay-nodes-card"
	// listID is the polling list of the nodes; it morphs its rows in place.
	listID = "relay-nodes-list"
	// shortFingerprintLen is how many characters of the fingerprint the row shows; the full value is in its title.
	shortFingerprintLen int = 12
)

// actionAttrs posts to path and swaps the whole card with the answer.
func actionAttrs(path string) templ.Attributes {
	return templ.Attributes{
		"hx-post":         path,
		"hx-target":       "#" + cardID,
		"hx-swap":         "outerHTML",
		"hx-disabled-elt": "this",
	}
}

// enableAttrs revokes (enabled false) or restores (enabled true) the node with the given id.
func enableAttrs(id string, enabled bool) templ.Attributes {
	attrs := actionAttrs(nodesPath + "/" + id + "/enabled")
	attrs["hx-vals"] = `{"enabled":"` + strconv.FormatBool(enabled) + `"}`
	return attrs
}

// removeAttrs forgets the node with the given id.
func removeAttrs(id string) templ.Attributes {
	return actionAttrs(nodesPath + "/" + id + "/delete")
}

// stateKey is the value of data-node-state: the node state, or "unchecked" before the first probe.
func stateKey(nodeState string) string {
	if nodeState == "" {
		return "unchecked"
	}
	return nodeState
}

// stateVariant picks the colour of the state badge.
func stateVariant(nodeState string) string {
	switch nodeState {
	case "online":
		return "ok"
	case "offline":
		return "warn"
	case "untrusted", "incompatible":
		return "error"
	default:
		return "muted"
	}
}

// shortFingerprint is the leading part of a fingerprint, enough to tell nodes apart by eye.
func shortFingerprint(fingerprint string) string {
	if len(fingerprint) <= shortFingerprintLen {
		return fingerprint
	}
	return fingerprint[:shortFingerprintLen] + "…"
}
