package state

import "net/url"

// PermissionsHostID is the shell of the permissions screen. It does not refresh: it holds the notice place and the body.
const PermissionsHostID = "bots-permissions"

// PermissionsBodyID is the body of the permissions screen. It polls itself and fetches again when an answer fires its event;
// it is the only element that morphs the lists.
const PermissionsBodyID = "bots-permissions-body"

// PermissionsChangedEvent is the event an answer fires on the body. The body then fetches its lists again, so they show what
// the server has after the answer.
const PermissionsChangedEvent = "permissions-changed"

// PermissionsStatusID is the notice place of the permissions screen, outside the body: the poll never clears it, and each
// action replaces it out of band.
const PermissionsStatusID = "bots-permissions-status"

// PermissionsPanelPath is the body of the permissions screen, polled by the screen and returned by each action.
const PermissionsPanelPath = "/bots/permissions/panel"

// PermissionDecisionPath is the endpoint that records the user's answer to one open request.
func PermissionDecisionPath(id string) string {
	return "/bots/permissions/requests/" + url.PathEscape(id) + "/decision"
}

// PermissionRevokePath is the endpoint that removes one grant.
func PermissionRevokePath(id string) string {
	return "/bots/permissions/grants/" + url.PathEscape(id) + "/revoke"
}

// Notices of the permissions screen.
const (
	// NoticePermissionDecided confirms a recorded decision.
	NoticePermissionDecided Notice = "permission_decided"
	// NoticePermissionRevoked confirms a removed grant.
	NoticePermissionRevoked Notice = "permission_revoked"
)

// PermissionRow is one request: open, or decided with its decision. Times are already formatted for the screen.
type PermissionRow struct {
	ID      string
	BotName string
	Action  string
	Target  string
	// Summary is what the request asks for, in words (a tool call); empty for the other actions.
	Summary string
	// Detail is the full text of what the request will run, shown in full in a collapsible block; empty when there is none.
	Detail string
	// OnceScope says what a one-time answer covers beyond the target: the Accept and Content-Type values and the body, by
	// its length and digest. It is empty for an action whose one-time answer covers its target alone.
	OnceScope string
	// AlwaysOffered says the open request offers allow always. It is false for an action that takes one-time answers only: an
	// agent start (see guard.OnceOnlyRequest), whose screen says why.
	AlwaysOffered bool
	Decision      string
	DecidedBy     string
	CreatedAt     string
	DecidedAt     string
}

// GrantRow is one allowance the user gave.
type GrantRow struct {
	ID      string
	BotName string
	Action  string
	Target  string
	// OnceScope is what a one-time grant covers beyond its target (see PermissionRow.OnceScope).
	OnceScope string
	Once      bool
	// Ignored is true for an always grant that covers nothing (an agent start, see guard.IgnoredGrant). It stays listed to be revoked.
	Ignored   bool
	DecidedBy string
	CreatedAt string
}

// PermissionsScreen is the permissions screen: the open requests, the decided ones and the grants, with the outcome of the
// last action.
type PermissionsScreen struct {
	Open    []PermissionRow
	Decided []PermissionRow
	Grants  []GrantRow
	Notice  Notice
	Failure string
}
